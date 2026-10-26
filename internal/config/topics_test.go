package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveTopicAppendsTable(t *testing.T) {
	p := pathsWith(t, "backend = \"exec\"\n# keep me\n")
	if err := SaveTopic(p, "myapp", "4242"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p.Config)
	want := "backend = \"exec\"\n# keep me\n\n[topics]\nmyapp = \"4242\"\n"
	if string(got) != want {
		t.Fatalf("got %q", got)
	}
}

func TestSaveTopicKeepsEverythingElse(t *testing.T) {
	example, err := os.ReadFile(filepath.Join("..", "..", "config.example.toml"))
	if err != nil {
		t.Fatal(err)
	}
	p := pathsWith(t, string(example))
	if err := SaveTopic(p, "myapp", "4242"); err != nil {
		t.Fatal(err)
	}
	if err := SaveTopic(p, "myapp", "4343"); err != nil {
		t.Fatal(err)
	}
	if err := SaveTopic(p, "my app.v2", "5"); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p.Config)
	before, _, _ := strings.Cut(string(example), "[topics]")
	if !strings.HasPrefix(string(got), before) {
		t.Fatal("bytes before [topics] changed")
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Topics["myapp"] != "4343" || cfg.Topics["my app.v2"] != "5" || len(cfg.Topics) != 2 {
		t.Fatalf("topics = %v", cfg.Topics)
	}
	if !strings.Contains(string(got), "# Written by sigillum") {
		t.Fatal("comment inside [topics] was dropped")
	}
}

func TestSaveTopicQuotedHeader(t *testing.T) {
	p := pathsWith(t, "[\"topics\"]\na = \"1\"\n")
	if err := SaveTopic(p, "b", "2"); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Topics["a"] != "1" || cfg.Topics["b"] != "2" {
		t.Fatalf("topics = %v", cfg.Topics)
	}
}

func TestSaveTopicBeforeNextTable(t *testing.T) {
	p := pathsWith(t, "[topics]\na = \"1\"\n\n[exec]\ncommand = [\"x\"]\n")
	if err := SaveTopic(p, "b", "2"); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Topics["a"] != "1" || cfg.Topics["b"] != "2" || cfg.Exec.Command[0] != "x" {
		t.Fatalf("cfg = %+v", cfg)
	}
}
