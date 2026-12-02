package adminapi

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"tekmapayamak/internal/app"
	"tekmapayamak/internal/platform/config"
	"tekmapayamak/internal/providers"
)

func TestAdminUploadRouteMatches(t *testing.T) {
	u := app.AdminUploadRoute{Method: http.MethodPost, Pattern: "/kyc/cases/{caseId}/documents"}
	tests := []struct {
		method, path string
		want         bool
	}{
		{"POST", "/kyc/cases/0193a1b2-c3d4/documents", true},
		{"post", "/kyc/cases/x/documents/", true},
		{"GET", "/kyc/cases/x/documents", false},
		{"POST", "/kyc/cases//documents", false},
		{"POST", "/kyc/cases/x/documents/y", false},
		{"POST", "/kyc/cases/x", false},
	}
	for _, tt := range tests {
		if got := u.Matches(tt.method, tt.path); got != tt.want {
			t.Errorf("Matches(%s %s) = %v, want %v", tt.method, tt.path, got, tt.want)
		}
	}
}

// The gate lets multipart requests to registered mounted upload routes
// carry up to maxUploadBody; every other mounted route keeps 1 MiB.
func TestMountedUploadBodyLimit(t *testing.T) {
	a := &app.App{Cfg: config.Config{Env: config.EnvTest}, Log: slog.New(slog.DiscardHandler), Providers: providers.NewRegistry()}
	a.AddAdminUploadRoute(http.MethodPost, "/support/attachments")
	s, err := NewServer(a)
	if err != nil {
		t.Fatal(err)
	}
	// The next handler reads the whole body, as a mounted handler would.
	h := s.gate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.Copy(io.Discard, r.Body)
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	multipartBody := func(size int) (*bytes.Buffer, string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "receipt.pdf")
		_, _ = fw.Write(bytes.Repeat([]byte("x"), size))
		_ = mw.Close()
		return &buf, mw.FormDataContentType()
	}
	send := func(path, contentType string, body io.Reader) int {
		req := httptest.NewRequest(http.MethodPost, basePath+path, body)
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	const big = 3 << 20 // over the JSON limit, under the upload limit
	body, ct := multipartBody(big)
	if code := send("/support/attachments", ct, body); code != http.StatusOK {
		t.Fatalf("registered upload route: %d", code)
	}
	body, ct = multipartBody(big)
	if code := send("/support/tickets", ct, body); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("unregistered route: %d", code)
	}
	if code := send("/support/attachments", "application/json", bytes.NewReader(bytes.Repeat([]byte(" "), big))); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("non-multipart request to an upload route: %d", code)
	}
	body, ct = multipartBody(maxUploadBody)
	if code := send("/support/attachments", ct, body); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("upload over the limit: %d", code)
	}
}
