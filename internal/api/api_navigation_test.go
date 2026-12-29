package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDocumentNavigationReturnsToApp(t *testing.T) {
	handler := documentNavigationGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusBadRequest, "invalid_download", "只能下载普通文件")
	}))
	request := httptest.NewRequest(http.MethodGet, "/api/sftp/host/download?path=%2Ftmp", nil)
	request.Header.Set("Sec-Fetch-Dest", "document")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther || recorder.Header().Get("Location") != "/" {
		t.Fatalf("failed navigation must return to the app, got %d %q", recorder.Code, recorder.Body.String())
	}
	if strings.Contains(recorder.Body.String(), "invalid_download") {
		t.Fatal("error body must not be rendered as a document")
	}
	if recorder.Header().Get("Content-Security-Policy") != "" {
		t.Fatal("redirect must not keep the sandboxed API policy")
	}
}

func TestDocumentNavigationRedirectsEmptyError(t *testing.T) {
	handler := documentNavigationGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	request := httptest.NewRequest(http.MethodGet, "/ws/sessions/abc", nil)
	request.Header.Set("Sec-Fetch-Dest", "document")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther {
		t.Fatalf("an empty 400 page must redirect too, got %d", recorder.Code)
	}
}

func TestDocumentNavigationKeepsDownloadsAndFetches(t *testing.T) {
	download := documentNavigationGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", "attachment; filename=\"a.txt\"")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("payload"))
	}))
	request := httptest.NewRequest(http.MethodGet, "/api/sftp/host/download?path=%2Fa.txt", nil)
	request.Header.Set("Sec-Fetch-Dest", "document")
	recorder := httptest.NewRecorder()
	download.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || recorder.Body.String() != "payload" {
		t.Fatalf("downloads must pass through, got %d %q", recorder.Code, recorder.Body.String())
	}

	fetch := documentNavigationGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusBadRequest, "invalid_download", "只能下载普通文件")
	}))
	request = httptest.NewRequest(http.MethodGet, "/api/sftp/host/download?path=%2Ftmp", nil)
	recorder = httptest.NewRecorder()
	fetch.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "invalid_download") {
		t.Fatalf("fetch errors must stay JSON, got %d %q", recorder.Code, recorder.Body.String())
	}
}
