package internal

import (
	"slices"
	"testing"
)

func TestGetConfig(t *testing.T) {
	data := map[string]string{
		"title":                "My Cluster",
		"bookmark-next-cloud":  " https://cloud.example.com | Tools ",
		"bookmark-grafana":     "https://grafana.example.com|Tools",
		"bookmark-no-category": "https://example.com",
		"bookmark-empty":       "",
		"unrelated":            "https://ignored.example.com",
	}
	manager := NewBookmarkManager(newTestClientset(t, data), "default", "gohome-config")

	t.Setenv("PAGE_TITLE", "")
	config, err := manager.GetConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if config.Title != "My Cluster" {
		t.Errorf("title = %q", config.Title)
	}
	want := []Bookmark{
		{Name: "No Category", URL: "https://example.com", Category: "General"},
		{Name: "Grafana", URL: "https://grafana.example.com", Category: "Tools"},
		{Name: "Next Cloud", URL: "https://cloud.example.com", Category: "Tools"},
	}
	if !slices.Equal(config.Bookmarks, want) {
		t.Errorf("got  %+v\nwant %+v", config.Bookmarks, want)
	}

	t.Setenv("PAGE_TITLE", "Override")
	if config, _ = manager.GetConfig(t.Context()); config.Title != "Override" {
		t.Errorf("title with PAGE_TITLE = %q", config.Title)
	}
}

func TestGetConfigWithoutConfigMap(t *testing.T) {
	t.Setenv("PAGE_TITLE", "")
	config, err := NewBookmarkManager(newTestClientset(t, nil), "default", "gohome-config").GetConfig(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if config.Title != "Go Home" || len(config.Bookmarks) == 0 {
		t.Errorf("expected the defaults, got %+v", config)
	}
}

func TestRedactAuthKey(t *testing.T) {
	for key, want := range map[string]string{
		"":                      "(not set)",
		"tskey-1234":            "(set, too short to redact)",
		"tskey-auth-secretabcd": "tskey-...abcd",
	} {
		if got := RedactAuthKey(key); got != want {
			t.Errorf("RedactAuthKey(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestParseTags(t *testing.T) {
	for list, want := range map[string][]string{
		"":                       nil,
		" , ":                    nil,
		"tag:gohome":             {"tag:gohome"},
		"tag:gohome, tag:other,": {"tag:gohome", "tag:other"},
	} {
		if got := ParseTags(list); !slices.Equal(got, want) {
			t.Errorf("ParseTags(%q) = %q, want %q", list, got, want)
		}
	}
}
