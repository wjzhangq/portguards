package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSender(t *testing.T) {
	var got map[string]string
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.Header.Get("Content-Type") != "application/json" {
			w.WriteHeader(400)
		}
		json.NewDecoder(r.Body).Decode(&got)
		if got["email"] == "fail@example.com" {
			w.WriteHeader(500)
		}
	}))
	defer srv.Close()
	s := NewSender(srv.URL, 5*time.Minute, time.Second)
	if err := s.Send(context.Background(), "zhangsan@example.com", "123456"); err != nil {
		t.Fatal(err)
	}
	if got["email"] != "zhangsan@example.com" || !strings.Contains(got["html"], "<b>123456</b>") ||
		!strings.Contains(got["html"], "5 分钟") || auth != "" {
		t.Fatalf("%v auth=%q", got, auth)
	}
	if err := s.Send(context.Background(), "fail@example.com", "1"); err == nil {
		t.Fatal("non-2xx must fail")
	}
	// HTML escaping of inserted values
	if err := s.Send(context.Background(), "x@example.com", "<script>"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got["html"], "<script>") {
		t.Fatal("code not escaped")
	}
}

func TestSenderTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	defer srv.Close()
	s := NewSender(srv.URL, time.Minute, 50*time.Millisecond)
	if err := s.Send(context.Background(), "a@example.com", "1"); err == nil {
		t.Fatal("expected timeout")
	}
}
