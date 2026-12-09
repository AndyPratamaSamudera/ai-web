package mailer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSend(t *testing.T) {
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		got = map[string]string{}
		for k, v := range r.MultipartForm.Value {
			got[k] = v[0]
		}
		if got["emailRecipient"] == "fail@example.com" {
			w.Write([]byte(`{"is_success":false,"message":"bad password"}`))
			return
		}
		w.Write([]byte(`{"is_success":true,"message":"sent"}`))
	}))
	defer srv.Close()

	m := &Mailer{URL: srv.URL, AccessCode: "ac", Sender: "me@example.com", SenderPassword: "pw"}
	if err := m.Send(context.Background(), "you@example.com", "Hello", "<b>hi</b>"); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"accessCode": "ac", "emailSender": "me@example.com", "senderPassword": "pw",
		"emailRecipient": "you@example.com", "subject": "Hello", "body": "<b>hi</b>"} {
		if got[k] != want {
			t.Errorf("%s = %q, want %q", k, got[k], want)
		}
	}
	if err := m.Send(context.Background(), "fail@example.com", "x", "y"); err == nil || !strings.Contains(err.Error(), "bad password") {
		t.Errorf("failure not reported: %v", err)
	}
	if err := (&Mailer{}).Send(context.Background(), "a@b.co", "x", "y"); err != ErrNotConfigured {
		t.Errorf("unconfigured: %v", err)
	}
}

func TestCodeEmailEscapesName(t *testing.T) {
	body := CodeEmail(`<script>x</script>`, "123456", "verification", 15)
	if strings.Contains(body, "<script>") || !strings.Contains(body, "123456") {
		t.Error("name not escaped or code missing")
	}
}
