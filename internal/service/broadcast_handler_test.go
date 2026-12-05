package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"ICPCRemoteControl/internal/data"
	"ICPCRemoteControl/internal/model"
)

func TestBroadcastConfigBaseURL(t *testing.T) {
	db, err := data.NewDB(filepath.Join(t.TempDir(), "icpc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := data.NewBroadcastRepo(db)
	handler := &BroadcastHandler{repo: repo}

	assertBaseURL := func(want string) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.GetConfig(response, httptest.NewRequest(http.MethodGet, "/api/broadcast/config", nil))
		var config model.BroadcastConfig
		if err := json.Unmarshal(response.Body.Bytes(), &config); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusOK || config.BaseURL != want {
			t.Fatalf("GET broadcast config: status %d, base_url %q, want %q", response.Code, config.BaseURL, want)
		}
	}

	assertBaseURL("http://icpc-server.local:8080")
	if err := repo.SetConfig("base_url", "https://room.example:8443/"); err != nil {
		t.Fatal(err)
	}
	assertBaseURL("https://room.example:8443")
}
