package azlogtail

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckForUpdateNoticesNewerReleaseOncePerDay(t *testing.T) {
	// Arrange
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		fmt.Fprint(w, `{"tag_name": "v0.10.0"}`)
	}))
	defer server.Close()
	cache := &diskCache{dir: t.TempDir()}
	t.Setenv("ACATAIL_NO_UPDATE_CHECK", "")

	// Act
	first := <-checkForUpdate(context.Background(), cache, "v0.9.1", server.URL)
	second := <-checkForUpdate(context.Background(), cache, "v0.9.1", server.URL)
	upToDate := <-checkForUpdate(context.Background(), cache, "v0.10.0", server.URL)

	// Assert
	if !strings.Contains(first, "azlogtail v0.10.0 is available (you have v0.9.1)") {
		t.Errorf("notice = %q", first)
	}
	if second != first {
		t.Errorf("cached notice = %q, want %q", second, first)
	}
	if upToDate != "" {
		t.Errorf("up-to-date notice = %q, want none", upToDate)
	}
	if requests != 1 {
		t.Errorf("GitHub was asked %d times, want once", requests)
	}
}

func TestCheckForUpdateSkipsDemoAndDevelopmentBuilds(t *testing.T) {
	// Arrange
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request for %s", r.URL)
	}))
	defer server.Close()
	cache := &diskCache{dir: t.TempDir()}

	// Act
	notices := []string{
		<-checkForUpdate(context.Background(), nil, "v0.1.0", server.URL),
		<-checkForUpdate(context.Background(), cache, "(devel)", server.URL),
		<-checkForUpdate(context.Background(), cache, "v0.4.1-0.20261201000000-6ef3899abcde", server.URL),
	}

	// Assert
	for i, n := range notices {
		if n != "" {
			t.Errorf("notice %d = %q, want none", i, n)
		}
	}
}
