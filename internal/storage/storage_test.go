package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func testSessionInput(id, modID string) SessionInput {
	now := time.Now().UTC()
	return SessionInput{ID: id, ModuleID: modID, EndTime: now, Status: "completed", Summary: "done"}
}

func TestStoreSaveAndReload(t *testing.T) {
	root := t.TempDir()
	store, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	res, err := store.Save(testSessionInput("S000041", "recon/sample"), "sample output\n")
	if err != nil {
		t.Fatal(err)
	}
	if res.ID == "" || res.SessionID != "S000041" || len(res.ArtifactLocations) != 1 {
		t.Fatalf("result = %#v", res)
	}

	reloaded, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	results, err := reloaded.ListResults()
	if err != nil || len(results) != 1 || results[0].ID != res.ID {
		t.Fatalf("results = %#v, err = %v", results, err)
	}
	artifacts, err := reloaded.ListArtifacts()
	if err != nil || len(artifacts) != 1 || artifacts[0].ResultID != res.ID {
		t.Fatalf("artifacts = %#v, err = %v", artifacts, err)
	}
	art, raw, err := reloaded.ReadArtifact(artifacts[0].ID)
	if err != nil || art.ModuleID != "recon/sample" || string(raw) != "sample output\n" {
		t.Fatalf("artifact = %#v raw = %q err = %v", art, raw, err)
	}

	emptyRes, err := reloaded.Save(testSessionInput("S000042", "recon/sample"), "")
	if err != nil || len(emptyRes.ArtifactLocations) != 0 {
		t.Fatalf("empty output result = %#v, err = %v", emptyRes, err)
	}
}

func TestStoreExportNoOverwrite(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	res, err := store.Save(testSessionInput("S000043", "recon/sample"), "export output")
	if err != nil {
		t.Fatal(err)
	}
	arts, _ := store.ListArtifacts()

	destRes := filepath.Join(t.TempDir(), "result.json")
	if err := store.ExportResult(res.ID, destRes); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(destRes)
	if err != nil || !json.Valid(data) {
		t.Fatalf("exported result = %q, err = %v", data, err)
	}
	if err := store.ExportArtifact(arts[0].ID, destRes); err == nil {
		t.Fatal("export overwrote existing file")
	}

	destArt := filepath.Join(t.TempDir(), "output.log")
	if err := store.ExportArtifact(arts[0].ID, destArt); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(destArt); err != nil || string(got) != "export output" {
		t.Fatalf("exported artifact = %q, err = %v", got, err)
	}
}

func TestStoreValidationAndPermissions(t *testing.T) {
	root := filepath.Join(t.TempDir(), "private")
	store, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetResult("../escape"); err == nil {
		t.Fatal("accepted traversal result ID")
	}
	res, err := store.Save(testSessionInput("S000044", "recon/sample"), "output")
	if err != nil {
		t.Fatal(err)
	}

	if runtime.GOOS != "windows" {
		for _, p := range []string{root, store.ResultsDir(), store.ArtifactsDir()} {
			if info, err := os.Stat(p); err != nil || info.Mode().Perm() != 0700 {
				t.Fatalf("dir %s mode = %v, err = %v", p, info, err)
			}
		}
		if info, err := os.Stat(filepath.Join(store.ResultsDir(), res.ID+".json")); err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("file mode = %v, err = %v", info, err)
		}
	}

	arts, _ := store.ListArtifacts()
	arts[0].Location = "../../outside"
	bad, _ := json.Marshal(arts[0])
	if err := os.WriteFile(filepath.Join(store.ArtifactsDir(), arts[0].ID+".json"), bad, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetArtifact(arts[0].ID); err == nil {
		t.Fatal("accepted traversal artifact location")
	}

	if err := os.WriteFile(filepath.Join(store.ResultsDir(), res.ID+".json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetResult(res.ID); err == nil || !strings.Contains(err.Error(), "decode") {
		t.Fatalf("corrupt result err = %v", err)
	}
}

func TestStoreRollbackOnSaveError(t *testing.T) {
	store, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(store.ResultsDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.ResultsDir(), []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Save(testSessionInput("S000045", "recon/sample"), "output"); err == nil {
		t.Fatal("expected error writing result into regular file path")
	}
	entries, err := os.ReadDir(store.ArtifactsDir())
	if err != nil || len(entries) != 0 {
		t.Fatalf("orphan artifacts left behind: %v, err = %v", entries, err)
	}
	if _, err := os.Stat(filepath.Join(store.ResultsDir(), "missing.log")); !errors.Is(err, os.ErrNotExist) && err == nil {
		t.Fatal("unexpected file stat success")
	}
}
