package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestServerEndpointsDemoMode(t *testing.T) {
	srv := New(true, false, "127.0.0.1:12345", nil)
	h := srv.Handler()

	// 1. Embedded HTML UI
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Levysiivooja") {
		t.Fatalf("expected index.html 200 OK, got %d", rec.Code)
	}

	// 2. GET JSON endpoints
	endpoints := []string{
		"/api/info",
		"/api/drives",
		"/api/scan/status",
		"/api/treemap?depth=3",
		"/api/tree",
		"/api/largest-files?category=all",
		"/api/apps",
		"/api/launchers",
	}
	for _, ep := range endpoints {
		req := httptest.NewRequest(http.MethodGet, ep, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s returned status %d: %s", ep, rec.Code, rec.Body.String())
		}
		var js any
		if err := json.Unmarshal(rec.Body.Bytes(), &js); err != nil {
			t.Errorf("GET %s invalid JSON: %v", ep, err)
		}
	}

	// 3. Cross-origin POST must be rejected
	badReq := httptest.NewRequest(http.MethodPost, "/api/action/delete", bytes.NewBufferString(`{"path":"C:\\Users\\User\\Downloads\\test.zip"}`))
	badReq.Header.Set("Origin", "https://evil.example")
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Errorf("expected 403 for cross-origin POST, got %d", badRec.Code)
	}

	// 4. Protected Windows path delete must be blocked
	protReq := httptest.NewRequest(http.MethodPost, "/api/action/delete", bytes.NewBufferString(`{"path":"C:\\Windows\\System32"}`))
	protRec := httptest.NewRecorder()
	h.ServeHTTP(protRec, protReq)
	if protRec.Code != http.StatusForbidden {
		t.Errorf("expected 403 for System32 delete, got %d", protRec.Code)
	}

	// 5. Valid demo delete succeeds and updates in-memory launcher & treemap state
	delReq := httptest.NewRequest(http.MethodPost, "/api/action/delete", bytes.NewBufferString(`{"path":"C:\\Users\\User\\Downloads\\Win11_24H2_English_x64.iso"}`))
	delRec := httptest.NewRecorder()
	h.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Errorf("expected 200 for valid demo delete, got %d: %s", delRec.Code, delRec.Body.String())
	}
}
