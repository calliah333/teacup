package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	defaultPasteName = "paste.txt"
	// Encrypted pastes are stored under a fixed name: the real one is part
	// of the ciphertext.
	encryptedPasteName = "encrypted.txt"
)

// pasteHandler stores text as a paste. Forms send it in the content field
// (or a content file part). CLI clients send it as the body of a PUT, or of
// a POST without a form Content-Type, with options in the query string;
// they get the view URL as plain text unless they accept JSON. The
// language field picks syntax highlighting; without it the filename, from
// the path or the filename field, does.
func (s *Server) pasteHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		w.Header().Set("Allow", "POST, PUT")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	raw := rawPaste(r)
	plain := raw && !strings.Contains(r.Header.Get("Accept"), "application/json")
	fail := func(f *uploadFailure) {
		if plain {
			http.Error(w, f.message, f.status)
			return
		}
		writeJSON(w, f.status, map[string]any{"success": false, "error": f.message})
	}

	// The body is read before any option: for raw pastes they come from
	// the query string, and reading them must not parse the body as a form.
	var content string
	var f *uploadFailure
	if raw {
		content, f = s.readRawPaste(w, r)
	} else {
		content, f = s.readFormPaste(w, r)
	}
	if f != nil {
		fail(f)
		return
	}
	if content == "" {
		fail(&uploadFailure{http.StatusBadRequest, "Paste content is required"})
		return
	}
	if !utf8.ValidString(content) {
		fail(&uploadFailure{http.StatusBadRequest, "Paste must be UTF-8 text"})
		return
	}

	opts, f := s.uploadOptions(r)
	if f != nil {
		fail(f)
		return
	}
	opts.paste = true
	opts.encrypted = formBool(r, "encrypted")
	language, ok := parseLanguage(r.FormValue("language"))
	if !ok {
		fail(&uploadFailure{http.StatusBadRequest, "Unknown language"})
		return
	}
	if opts.encrypted && language != "" {
		fail(&uploadFailure{http.StatusBadRequest, "The language of an encrypted paste belongs in its encrypted content"})
		return
	}
	opts.language = language
	filename := pasteFilename(cmp.Or(r.PathValue("filename"), r.FormValue("filename")))
	if opts.encrypted {
		if !isBase64URL(content) {
			fail(&uploadFailure{http.StatusBadRequest, "Encrypted content must be unpadded base64url"})
			return
		}
		filename = encryptedPasteName
	}
	uploaded, f := s.storeFile(r, filename, int64(len(content)), strings.NewReader(content), opts)
	if f != nil {
		fail(f)
		return
	}
	viewURL := absoluteURL(r, "/p/"+uploaded.Hash)
	if plain {
		h := w.Header()
		h.Set("Content-Type", "text/plain; charset=utf-8")
		h.Set("X-Deletion-URL", uploaded.DeletionURL)
		io.WriteString(w, viewURL+"\n")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":      true,
		"hash":         uploaded.Hash,
		"filename":     uploaded.Filename,
		"url":          viewURL,
		"raw_url":      uploaded.URL,
		"deletion_url": uploaded.DeletionURL,
	})
}

// rawPaste reports whether the request body is the paste itself rather
// than a form: any PUT, and POSTs without a form Content-Type.
func rawPaste(r *http.Request) bool {
	if r.Method == http.MethodPut {
		return true
	}
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return mediaType != "application/x-www-form-urlencoded" && !strings.HasPrefix(mediaType, "multipart/")
}

func (s *Server) pasteTooLarge() *uploadFailure {
	return &uploadFailure{http.StatusRequestEntityTooLarge, fmt.Sprintf("Paste exceeds maximum size of %d MB", s.cfg.MaxFileSize>>20)}
}

// readRawPaste reads the request body, up to MAX_FILE_SIZE_MB.
func (s *Server) readRawPaste(w http.ResponseWriter, r *http.Request) (string, *uploadFailure) {
	// Refusing a declared oversize body up front spares curl sending it
	// after "Expect: 100-continue".
	if r.ContentLength > s.cfg.MaxFileSize {
		return "", s.pasteTooLarge()
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxFileSize)
	b, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return "", s.pasteTooLarge()
		}
		return "", &uploadFailure{http.StatusBadRequest, "Failed to read paste"}
	}
	return string(b), nil
}

// readFormPaste parses the form and returns its content field or part.
func (s *Server) readFormPaste(w http.ResponseWriter, r *http.Request) (string, *uploadFailure) {
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxFileSize+multipartOverhead)
	var err error
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		if err = r.ParseMultipartForm(multipartMemory); err == nil {
			defer r.MultipartForm.RemoveAll()
		}
	} else {
		err = r.ParseForm()
	}
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return "", s.pasteTooLarge()
		}
		return "", &uploadFailure{http.StatusBadRequest, "Invalid form"}
	}

	content := r.PostFormValue("content")
	if content == "" && r.MultipartForm != nil && len(r.MultipartForm.File["content"]) == 1 {
		content, err = readPart(r.MultipartForm.File["content"][0])
		if err != nil {
			log.Printf("Error reading paste: %v", err)
			return "", &uploadFailure{http.StatusInternalServerError, "Failed to read paste"}
		}
	}
	return content, nil
}

func readPart(fh *multipart.FileHeader) (string, error) {
	f, err := fh.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return string(b), err
}

// isBase64URL reports whether s holds only base64url characters, the
// encoding of encrypted pastes (unpadded, so no '=').
func isBase64URL(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return s != ""
}

// pasteFilename keeps the last path element of name and gives it a .txt
// extension when it has none.
func pasteFilename(name string) string {
	name = filepath.Base(strings.TrimSpace(strings.ReplaceAll(name, "\\", "/")))
	if name == "" || name == "." || name == "/" {
		return defaultPasteName
	}
	if filepath.Ext(name) == "" {
		name += ".txt"
	}
	return name
}

// pasteViewHandler renders /p/{hash}. Pastes with a view limit are
// confirmed first and use up a view when rendered. Encrypted pastes get a
// page whose script fetches the ciphertext from the raw URL and decrypts
// it; that fetch, not the page, counts or uses up the view.
func (s *Server) pasteViewHandler(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.files.get(r.PathValue("hash"))
	if !ok || !rec.Paste {
		renderNotFound(w)
		return
	}
	if rec.Encrypted {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		st := pasteState{Limited: rec.MaxViews > 0}
		if st.Limited {
			st.ViewsLeft = rec.viewsLeft()
		}
		renderEncryptedPaste(w, rec, st)
		return
	}
	if rec.MaxViews > 0 {
		s.serveLimited(w, r, rec, func(f *os.File, _ os.FileInfo, viewsLeft int) {
			renderPaste(w, rec, f, pasteState{Limited: true, ViewsLeft: viewsLeft, Deleted: viewsLeft == 0})
		})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	f, _, ok := s.openFile(rec)
	if !ok {
		renderNotFound(w)
		return
	}
	defer f.Close()
	if s.countsAsView(r) {
		s.countView(rec.Hash)
	}
	renderPaste(w, rec, f, pasteState{})
}
