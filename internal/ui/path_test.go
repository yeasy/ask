package ui

import (
	"path/filepath"
	"testing"
)

func TestTildePath(t *testing.T) {
	home := filepath.FromSlash("/home/me")
	if !filepath.IsAbs(home) {
		home = filepath.Join(`C:\`, "Users", "me") // Windows: absolute paths need a volume
	}
	sep := string(filepath.Separator)
	cases := map[string]string{
		home:                                   "~",
		home + sep:                             "~",
		filepath.Join(home, "projects", "x"):   "~" + sep + filepath.Join("projects", "x"),
		home + "g" + sep + "x":                 home + "g" + sep + "x", // not a path component boundary
		filepath.Join(filepath.Dir(home), "u"): filepath.Join(filepath.Dir(home), "u"),
		"relative" + sep + "path":              "relative" + sep + "path",
		"":                                     "",
	}
	for in, want := range cases {
		if got := tildePath(in, home); got != want {
			t.Errorf("tildePath(%q) = %q, want %q", in, got, want)
		}
	}
	if got := tildePath(filepath.Join(home, "x"), ""); got != filepath.Join(home, "x") {
		t.Errorf("unknown home: got %q", got)
	}
}
