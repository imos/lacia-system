package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/imos/lacia-system/internal/effect/disk"
)

func TestReadFile(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, "local"), 0700)
	pdf := []byte("%PDF-1.7\nexample")
	os.WriteFile(filepath.Join(root, "local", "a.pdf"), pdf, 0600)
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "private.pdf"), pdf, 0600)
	os.Symlink(filepath.Join(outside, "private.pdf"), filepath.Join(root, "local", "escape.pdf"))
	os.Symlink(outside, filepath.Join(root, "local", "escape"))
	os.WriteFile(filepath.Join(root, "local", "empty.png"), nil, 0600)
	os.WriteFile(filepath.Join(root, "local", "photo.png"), []byte("\x89PNG\r\n\x1a\nimage"), 0600)
	f, _ := os.Create(filepath.Join(root, "local", "big.pdf"))
	f.Truncate(MaxAttachmentBytes + 1)
	f.Close()
	for _, path := range []string{"../private.pdf", "/mnt/data/a.pdf", "escape.pdf", "escape/private.pdf", "empty.png", "big.pdf", "missing.pdf", "a\n.pdf", ".hidden", "."} {
		if _, _, err := ReadFile(root, path); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
	name, data, err := ReadFile(root, "a.pdf")
	if err != nil || name != "a.pdf" || !bytes.Equal(data, pdf) {
		t.Fatalf("read = %s %q %v", name, data, err)
	}
	// Any kind of file may be attached.
	if name, data, err := ReadFile(root, "photo.png"); err != nil || name != "photo.png" || len(data) == 0 {
		t.Fatalf("read image = %s %v", name, err)
	}
	// A replacement of the export directory cannot redirect reads outside the repository.
	os.Rename(filepath.Join(root, "local"), filepath.Join(root, "old-local"))
	os.Symlink(outside, filepath.Join(root, "local"))
	if _, _, err := ReadFile(root, "private.pdf"); err == nil {
		t.Fatal("followed external local root")
	}
}

func TestSendFileMultipartAndRestartDedup(t *testing.T) {
	pdf := []byte("%PDF-1.7\nattachment")
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/channels/channel/messages" || r.Header.Get("Authorization") != "Bot test" {
			t.Error("route/auth")
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			return
		}
		var payload struct {
			Nonce    string `json:"nonce"`
			Enforce  bool   `json:"enforce_nonce"`
			Mentions struct {
				Parse []string `json:"parse"`
			} `json:"allowed_mentions"`
			Attachments []struct {
				ID       int    `json:"id"`
				Filename string `json:"filename"`
			} `json:"attachments"`
		}
		if err := json.Unmarshal([]byte(r.FormValue("payload_json")), &payload); err != nil {
			t.Error(err)
		}
		if payload.Nonce == "" || len(payload.Nonce) > 25 || !payload.Enforce || len(payload.Mentions.Parse) != 0 || len(payload.Attachments) != 1 || payload.Attachments[0].Filename != "out.pdf" {
			t.Errorf("payload=%+v", payload)
		}
		f, header, err := r.FormFile("files[0]")
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		data, _ := io.ReadAll(f)
		if header.Filename != "out.pdf" || !bytes.Equal(data, pdf) {
			t.Error("wrong attachment")
		}
		fmt.Fprintf(w, `{"id":"message","channel_id":"channel","attachments":[{"id":"file","filename":"out.pdf","size":%d}]}`, len(pdf))
	}))
	defer server.Close()
	cfg := Config{State: testDir(t, t.TempDir()), StateName: "discord.json", Token: "test", api: server.URL}
	b := New(cfg)
	result, err := b.SendFile(context.Background(), "channel", "request-a", "out.pdf", pdf)
	if err != nil || result.Status != "sent" || result.MessageID != "message" {
		t.Fatalf("result=%+v %v", result, err)
	}
	b = New(cfg)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			result, err := b.SendFile(context.Background(), "channel", "different-request", "renamed.pdf", pdf)
			if err != nil || result.Status != "sent" {
				t.Errorf("repeat=%+v %v", result, err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func TestSendFileUnknownNeverRetries(t *testing.T) {
	for _, failure := range []string{"timeout", "429", "500", "empty", "no-attachment", "wrong-size", "redirect"} {
		t.Run(failure, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				switch failure {
				case "timeout":
					conn, _, _ := w.(http.Hijacker).Hijack()
					conn.Close()
				case "429":
					w.WriteHeader(429)
					io.WriteString(w, `{"retry_after":0}`)
				case "500":
					w.WriteHeader(500)
				case "redirect":
					w.Header().Set("Location", "/other")
					w.WriteHeader(307)
				case "empty":
					io.WriteString(w, `{`)
				case "no-attachment":
					io.WriteString(w, `{"id":"message","channel_id":"channel"}`)
				case "wrong-size":
					io.WriteString(w, `{"id":"message","channel_id":"channel","attachments":[{"id":"file","filename":"out.pdf","size":1}]}`)
				}
			}))
			defer server.Close()
			cfg := Config{State: testDir(t, t.TempDir()), StateName: "discord.json", api: server.URL}
			b := New(cfg)
			pdf := []byte("%PDF-test")
			result, err := b.SendFile(context.Background(), "channel", "request", "out.pdf", pdf)
			if err == nil || result.Status != "unknown" {
				t.Fatalf("result=%+v %v", result, err)
			}
			result, err = New(cfg).SendFile(context.Background(), "channel", "request", "out.pdf", pdf)
			if err != nil || result.Status != "unknown" || calls.Load() != 1 {
				t.Fatalf("repeat=%+v %v calls=%d", result, err, calls.Load())
			}
		})
	}
}

func TestSendFileNoNetworkWithoutDurableClaim(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer server.Close()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "blocked"), []byte("file"), 0600)
	for _, state := range []*disk.Dir{nil, testDir(t, root)} {
		_, err := New(Config{State: state, StateName: "blocked/discord.json", api: server.URL}).SendFile(context.Background(), "channel", "request", "out.pdf", []byte("%PDF-test"))
		if err == nil {
			t.Fatal("accepted missing state")
		}
	}
	if calls != 0 {
		t.Fatal("sent without claim")
	}
}

func TestSendFileValidation(t *testing.T) {
	b := New(Config{State: testDir(t, t.TempDir()), StateName: "discord.json"})
	for _, data := range [][]byte{nil, []byte("%PDF-" + strings.Repeat("x", MaxAttachmentBytes))} {
		if _, err := b.SendFile(context.Background(), "channel", "request", "out.pdf", data); err == nil {
			t.Fatal("accepted an empty or too large file")
		}
	}
	if _, err := b.SendFile(context.Background(), "channel", "request", "../out.txt", []byte("text")); err == nil {
		t.Fatal("accepted a name with a path")
	}
}
