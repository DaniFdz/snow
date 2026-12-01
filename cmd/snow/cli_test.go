package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestCLIFlagPlacement(t *testing.T) {
	for _, tc := range []struct {
		args []string
		ids  string
	}{
		{[]string{"--json", "list", "formigal"}, "formigal-panticosa"},
		{[]string{"list", "formigal", "--json", "baqueira"}, "formigal-panticosa baqueira-beret"},
		{[]string{"--country", "ES", "list", "formigal", "--json=true"}, "formigal-panticosa"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var out, stderr bytes.Buffer
			var rows []struct{ ID string }
			if err := run(context.Background(), tc.args, &out, &stderr); err != nil || stderr.Len() != 0 {
				t.Fatalf("run = %v, stderr = %q", err, stderr.String())
			}
			if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
				t.Fatalf("want matching resorts as JSON, got %q", out.String())
			}
			var ids []string
			for _, row := range rows {
				ids = append(ids, row.ID)
			}
			if got := strings.Join(ids, " "); got != tc.ids {
				t.Fatalf("resorts = %q, want %q", got, tc.ids)
			}
		})
	}
}

func TestCLICommandErrors(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		json   bool
		reason string
	}{
		{[]string{"forecast", "formigal", "--days", "bad", "--json"}, true, "invalid value"},
		{[]string{"--days", "0", "forecast", "formigal", "--json"}, true, "--days must be between"},
		{[]string{"--json", "forecast", "--days"}, true, "flag needs an argument"},
		{[]string{"compare", "--json"}, true, "is required"},
		{[]string{"--from", "forecast", "compare", "--days", "0", "--json"}, true, "--days must be between"},
		{[]string{"typo", "--json"}, true, "unknown command"},
		{[]string{"typo", "--region", "--json"}, false, "unknown command"},
		{[]string{"--region", "--json", "list", "--bogus"}, false, "flag provided but not defined"},
		{[]string{"list", "--days", "--json"}, true, "flag provided but not defined"},
		{[]string{"list", "--", "--json"}, false, "no resorts matched"},
		{[]string{"list", "--region", "--", "--json"}, true, "no resorts matched"},
		{[]string{"--json", "list", "--bogus", "--json=false"}, false, "flag provided but not defined"},
		{[]string{"list", "--json=bogus", "--json=true"}, true, "invalid boolean value"},
		{[]string{"list", "--json", "false"}, true, "no resorts matched"},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			var out, stderr bytes.Buffer
			if err := run(context.Background(), tc.args, &out, &stderr); err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("want failure containing %q, got %v", tc.reason, err)
			}
			if tc.json {
				var payload map[string]string
				if err := json.Unmarshal(out.Bytes(), &payload); err != nil || len(payload) != 1 || !strings.Contains(payload["error"], tc.reason) || stderr.Len() != 0 {
					t.Fatalf("want a single JSON error on stdout, stdout = %q, stderr = %q", out.String(), stderr.String())
				}
			} else if out.Len() != 0 || !strings.Contains(stderr.String(), "error:") || !strings.Contains(stderr.String(), tc.reason) {
				t.Fatalf("want a text error on stderr, stdout = %q, stderr = %q", out.String(), stderr.String())
			}
		})
	}
}

func TestCLIRootHelpWithJSON(t *testing.T) {
	for _, help := range []string{"--help", "help"} {
		var out, stderr bytes.Buffer
		args := []string{"--json", help}
		if err := run(context.Background(), args, &out, &stderr); err != nil || stderr.Len() != 0 || !strings.Contains(out.String(), "Commands:") {
			t.Fatalf("%v: want root help, run = %v, stdout = %q, stderr = %q", args, err, out.String(), stderr.String())
		}
	}
}

func TestCLICommandHelp(t *testing.T) {
	for _, tc := range []struct{ command, usage, option string }{
		{"status", "status", "no-recent"},
		{"forecast", "forecast", "(default 7)"},
		{"climatology", "climatology", "2015..2025"},
		{"clim", "climatology", "window"},
		{"compare", "compare", "sort"},
		{"list", "list", "country"},
		{"skill", "skill", "json"},
	} {
		t.Run(tc.command, func(t *testing.T) {
			var out, stderr bytes.Buffer
			args := []string{tc.command, "--json", "--help"}
			if err := run(context.Background(), args, &out, &stderr); err != nil || stderr.Len() != 0 {
				t.Fatalf("run = %v, stderr = %q", err, stderr.String())
			}
			for _, want := range []string{"Usage: snow " + tc.usage, tc.option, "Example:\n  snow " + tc.usage} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("help lacks %q: %s", want, out.String())
				}
			}
		})
	}
}

func TestCLISkillMatchesCanonicalFile(t *testing.T) {
	want, err := os.ReadFile("../../skills/snow/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	var out, stderr bytes.Buffer
	if err := run(context.Background(), []string{"--json", "skill"}, &out, &stderr); err != nil || stderr.Len() != 0 {
		t.Fatalf("run = %v, stderr = %q", err, stderr.String())
	}
	if !bytes.Equal(out.Bytes(), want) {
		t.Fatalf("skill output differs from canonical file: %d bytes, want %d", out.Len(), len(want))
	}
}
