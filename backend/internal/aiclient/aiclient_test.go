package aiclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDoSendsSharedKeyAndJSON(t *testing.T) {
	var gotKey, gotType, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey, gotType, gotPath = r.Header.Get(KeyHeader), r.Header.Get("Content-Type"), r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New(srv.URL+"/", " secret-key ", time.Second)
	resp, err := c.Do(context.Background(), http.MethodPost, "/forecast", strings.NewReader(`{}`))
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, "secret-key", gotKey)
	assert.Equal(t, "application/json", gotType)
	assert.Equal(t, "/forecast", gotPath)
}

func TestConfigured(t *testing.T) {
	assert.False(t, New("", "k", time.Second).Configured())
	assert.True(t, New("http://ai:8000", "", time.Second).Configured())
}
