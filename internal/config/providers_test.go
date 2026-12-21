package config

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUnsetEnvVars(t *testing.T) {
	t.Setenv("SAKI_TEST_SET_KEY", "secret")
	t.Setenv("SAKI_TEST_UNSET_KEY", "")

	cases := []struct {
		in   string
		want []string
	}{
		{"plain-key", nil},
		{"", nil},
		{"{SAKI_TEST_SET_KEY}", nil},
		{"{SAKI_TEST_UNSET_KEY}", []string{"SAKI_TEST_UNSET_KEY"}},
		{"Bearer {SAKI_TEST_UNSET_KEY} and {SAKI_TEST_SET_KEY}", []string{"SAKI_TEST_UNSET_KEY"}},
		{"{SAKI_TEST_UNSET_KEY}/{SAKI_TEST_UNSET_KEY}", []string{"SAKI_TEST_UNSET_KEY"}},
		{"{1BAD} {}", nil},
	}
	for _, tc := range cases {
		got := UnsetEnvVars(tc.in)
		if len(got) != len(tc.want) {
			t.Fatalf("UnsetEnvVars(%q) = %v, want %v", tc.in, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("UnsetEnvVars(%q) = %v, want %v", tc.in, got, tc.want)
			}
		}
	}
}

func TestFetchOpenAIModelsSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization = %q, want Bearer test-key", got)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"b-model"},{"id":"a-model"}]}`))
	}))
	defer srv.Close()

	ids, err := FetchOpenAIModels(context.Background(), srv.URL+"/v1", "test-key")
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "a-model" || ids[1] != "b-model" {
		t.Fatalf("ids = %v, want sorted [a-model b-model]", ids)
	}
}

func TestFetchOpenAIModelsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("upstream exploded"))
	}))
	defer srv.Close()

	_, err := FetchOpenAIModels(context.Background(), srv.URL+"/v1", "")
	if err == nil {
		t.Fatal("err = nil, want HTTP 500 error")
	}
	if !strings.Contains(err.Error(), "HTTP 500") || !strings.Contains(err.Error(), "upstream exploded") {
		t.Fatalf("err = %q, want status + body", err)
	}
}

func TestFetchOpenAIModelsUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // nothing listening now: connection refused

	_, err := FetchOpenAIModels(context.Background(), url+"/v1", "")
	if err == nil {
		t.Fatal("err = nil, want connection error")
	}
	// The error must name the endpoint so the TUI message is actionable.
	if !strings.Contains(err.Error(), url+"/v1/models") {
		t.Fatalf("err = %q, want it to mention %s/v1/models", err, url)
	}
}
