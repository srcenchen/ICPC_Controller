package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParallelRelayRetryAndRangeFallback(t *testing.T) {
	content := bytes.Repeat([]byte("sample-contents"), 640001)
	file := RelayFile{Name: "payload.bin", SHA256: fmt.Sprintf("%x", sha256.Sum256(content)), Size: int64(len(content))}
	for _, fallback := range []bool{false, true} {
		var active, peak, failed atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer test" {
				t.Error("missing auth")
			}
			n := active.Add(1)
			defer active.Add(-1)
			for current := peak.Load(); current < n; current = peak.Load() {
				if peak.CompareAndSwap(current, n) {
					break
				}
			}
			time.Sleep(25 * time.Millisecond)
			if fallback {
				r.Header.Del("Range")
			} else if strings.HasPrefix(r.Header.Get("Range"), "bytes=2097152-") && failed.CompareAndSwap(0, 1) {
				w.WriteHeader(503)
				return
			}
			http.ServeContent(w, r, file.Name, time.Time{}, bytes.NewReader(content))
		}))
		path := filepath.Join(t.TempDir(), file.Name)
		err := pullVerifiedFile(context.Background(), DeploymentConfig{CloudURL: server.URL, Token: "test"}, file, path, "/data")
		server.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !fallback && (failed.Load() != 1 || peak.Load() < 2 || peak.Load() > 4) {
			t.Fatalf("failed=%d peak=%d", failed.Load(), peak.Load())
		}
		if hash, err := fileSHA256(path); err != nil || hash != file.SHA256 {
			t.Fatal(hash, err)
		}
	}
}
