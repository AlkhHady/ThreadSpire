package storage

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

type Result struct {
	ID                string          `json:"id"`
	SessionID         string          `json:"session_id"`
	ModuleID          string          `json:"module_id"`
	Timestamp         time.Time       `json:"timestamp"`
	Status            string          `json:"status"`
	Summary           string          `json:"summary"`
	ExitCode          *int            `json:"exit_code,omitempty"`
	StructuredData    json.RawMessage `json:"structured_data,omitempty"`
	Error             string          `json:"error,omitempty"`
	ArtifactLocations []string        `json:"artifact_locations,omitempty"`
}

type Artifact struct {
	ID        string    `json:"id"`
	ResultID  string    `json:"result_id"`
	SessionID string    `json:"session_id"`
	ModuleID  string    `json:"module_id"`
	CreatedAt time.Time `json:"created_at"`
	Name      string    `json:"name"`
	MediaType string    `json:"media_type"`
	Location  string    `json:"location"`
	SizeBytes int64     `json:"size_bytes"`
}

type SessionInput struct {
	ID             string
	ModuleID       string
	EndTime        time.Time
	Status         string
	Summary        string
	ExitCode       *int
	StructuredData json.RawMessage
	Error          string
	RawArtifact    []byte
	ArtifactName   string
	ArtifactType   string
}

type Store struct {
	root         string
	resultsDir   string
	artifactsDir string
}

var errArtifactPending = errors.New("artifact result is not committed")

func New(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("storage root is empty")
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}
	s := &Store{
		root:         absRoot,
		resultsDir:   filepath.Join(absRoot, "results"),
		artifactsDir: filepath.Join(absRoot, "artifacts"),
	}
	for _, dir := range []string{s.root, s.resultsDir, s.artifactsDir} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, fmt.Errorf("create storage directory %s: %w", dir, err)
		}
		if err := os.Chmod(dir, 0700); err != nil {
			return nil, fmt.Errorf("restrict storage directory %s: %w", dir, err)
		}
	}
	return s, nil
}

func NewDefault() (*Store, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("locate user storage directory: %w", err)
	}
	return New(filepath.Join(base, "threadspire"))
}

func (s *Store) ResultsDir() string   { return s.resultsDir }
func (s *Store) ArtifactsDir() string { return s.artifactsDir }
func (s *Store) RootDir() string      { return s.root }

func (s *Store) Save(in SessionInput, rawOutput string) (Result, error) {
	if !validSessionID(in.ID) || !validModuleID(in.ModuleID) || in.EndTime.IsZero() || !validStatus(in.Status) {
		return Result{}, fmt.Errorf("session does not have complete result metadata")
	}
	res := Result{
		SessionID:      in.ID,
		ModuleID:       in.ModuleID,
		Timestamp:      in.EndTime,
		Status:         in.Status,
		Summary:        in.Summary,
		ExitCode:       in.ExitCode,
		StructuredData: slices.Clone(in.StructuredData),
		Error:          in.Error,
	}
	artifactData := []byte(rawOutput)
	artifactName, artifactType := "output.log", "text/plain; charset=utf-8"
	if len(in.RawArtifact) > 0 {
		artifactData = in.RawArtifact
		artifactName = in.ArtifactName
		artifactType = in.ArtifactType
		ext := filepath.Ext(artifactName)
		if artifactName == "" || filepath.Base(artifactName) != artifactName || (ext != ".log" && ext != ".xml") {
			return Result{}, fmt.Errorf("invalid artifact name")
		}
		if artifactType == "" {
			artifactType = "application/octet-stream"
		}
	}

	var artifact Artifact
	var rawPath, metaPath string
	var rawCreated, metaCreated bool
	cleanup := func() {
		if metaCreated {
			_ = os.Remove(metaPath)
		}
		if rawCreated {
			_ = os.Remove(rawPath)
		}
	}

	if len(artifactData) > 0 {
		id, err := newID("A")
		if err != nil {
			return Result{}, err
		}
		loc := filepath.ToSlash(filepath.Join("artifacts", id+filepath.Ext(artifactName)))
		artifact = Artifact{
			ID:        id,
			SessionID: in.ID,
			ModuleID:  in.ModuleID,
			CreatedAt: in.EndTime,
			Name:      artifactName,
			MediaType: artifactType,
			Location:  loc,
			SizeBytes: int64(len(artifactData)),
		}
		rawPath = filepath.Join(s.root, filepath.FromSlash(loc))
		if err := writeNoReplace(rawPath, artifactData, 0600); err != nil {
			return Result{}, fmt.Errorf("write raw output artifact: %w", err)
		}
		rawCreated = true
	}

	var err error
	res.ID, err = newID("R")
	if err != nil {
		cleanup()
		return Result{}, err
	}
	if len(artifactData) > 0 {
		artifact.ResultID = res.ID
		metaPath = filepath.Join(s.artifactsDir, artifact.ID+".json")
		if err := writeJSONNoReplace(metaPath, artifact); err != nil {
			cleanup()
			return Result{}, fmt.Errorf("write artifact metadata: %w", err)
		}
		metaCreated = true
		res.ArtifactLocations = []string{artifact.Location}
	}
	if err := writeJSONNoReplace(filepath.Join(s.resultsDir, res.ID+".json"), res); err != nil {
		cleanup()
		return Result{}, fmt.Errorf("write result metadata: %w", err)
	}
	return res, nil
}

func (s *Store) ListResults() ([]Result, error) {
	entries, err := os.ReadDir(s.resultsDir)
	if err != nil {
		return nil, fmt.Errorf("read result directory: %w", err)
	}
	results := make([]Result, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		res, err := s.GetResult(strings.TrimSuffix(entry.Name(), ".json"))
		if err != nil {
			return nil, err
		}
		results = append(results, res)
	}
	slices.SortFunc(results, func(a, b Result) int { return b.Timestamp.Compare(a.Timestamp) })
	return results, nil
}

func (s *Store) GetResult(id string) (Result, error) {
	if !validID(id, "R") {
		return Result{}, fmt.Errorf("invalid result ID %q", id)
	}
	var res Result
	if err := readJSON(filepath.Join(s.resultsDir, id+".json"), &res); err != nil {
		return Result{}, fmt.Errorf("read result %s: %w", id, err)
	}
	if res.ID != id || !validSessionID(res.SessionID) || !validModuleID(res.ModuleID) || !validStatus(res.Status) || res.Timestamp.IsZero() {
		return Result{}, fmt.Errorf("invalid result metadata %s", id)
	}
	for _, loc := range res.ArtifactLocations {
		if !validArtifactLocation(loc) {
			return Result{}, fmt.Errorf("invalid artifact location in result %s", id)
		}
	}
	return res, nil
}

func (s *Store) ListArtifacts() ([]Artifact, error) {
	entries, err := os.ReadDir(s.artifactsDir)
	if err != nil {
		return nil, fmt.Errorf("read artifact directory: %w", err)
	}
	artifacts := make([]Artifact, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		art, err := s.GetArtifact(strings.TrimSuffix(entry.Name(), ".json"))
		if errors.Is(err, errArtifactPending) {
			continue
		}
		if err != nil {
			return nil, err
		}
		artifacts = append(artifacts, art)
	}
	slices.SortFunc(artifacts, func(a, b Artifact) int { return b.CreatedAt.Compare(a.CreatedAt) })
	return artifacts, nil
}

func (s *Store) GetArtifact(id string) (Artifact, error) {
	if !validID(id, "A") {
		return Artifact{}, fmt.Errorf("invalid artifact ID %q", id)
	}
	var art Artifact
	if err := readJSON(filepath.Join(s.artifactsDir, id+".json"), &art); err != nil {
		return Artifact{}, fmt.Errorf("read artifact %s: %w", id, err)
	}
	ext := filepath.Ext(art.Name)
	if art.ID != id || !validID(art.ResultID, "R") || !validSessionID(art.SessionID) || !validModuleID(art.ModuleID) || art.CreatedAt.IsZero() || !validArtifactLocation(art.Location) || (ext != ".log" && ext != ".xml") || art.Location != "artifacts/"+id+ext || art.SizeBytes < 0 {
		return Artifact{}, fmt.Errorf("invalid artifact metadata %s", id)
	}
	res, err := s.GetResult(art.ResultID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Artifact{}, fmt.Errorf("artifact %s: %w", id, errArtifactPending)
		}
		return Artifact{}, fmt.Errorf("artifact %s result: %w", id, err)
	}
	if res.SessionID != art.SessionID || res.ModuleID != art.ModuleID || !slices.Contains(res.ArtifactLocations, art.Location) {
		return Artifact{}, fmt.Errorf("artifact %s is not linked by its result", id)
	}
	info, err := os.Lstat(filepath.Join(s.root, filepath.FromSlash(art.Location)))
	if err != nil {
		return Artifact{}, fmt.Errorf("artifact %s data: %w", id, err)
	}
	if !info.Mode().IsRegular() || info.Size() != art.SizeBytes {
		return Artifact{}, fmt.Errorf("artifact %s data does not match metadata", id)
	}
	return art, nil
}

func (s *Store) ReadArtifact(id string) (Artifact, []byte, error) {
	art, err := s.GetArtifact(id)
	if err != nil {
		return Artifact{}, nil, err
	}
	data, err := os.ReadFile(filepath.Join(s.root, filepath.FromSlash(art.Location)))
	if err != nil {
		return Artifact{}, nil, fmt.Errorf("read artifact %s data: %w", id, err)
	}
	return art, data, nil
}

func (s *Store) ExportResult(id, destination string) error {
	res, err := s.GetResult(id)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return fmt.Errorf("encode result: %w", err)
	}
	return writeNoReplace(destination, append(data, '\n'), 0600)
}

func (s *Store) ExportArtifact(id, destination string) error {
	art, err := s.GetArtifact(id)
	if err != nil {
		return err
	}
	return copyNoReplace(filepath.Join(s.root, filepath.FromSlash(art.Location)), destination, 0600)
}

func writeJSONNoReplace(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode metadata: %w", err)
	}
	return writeNoReplace(path, append(data, '\n'), 0600)
}

func readJSON(path string, dst any) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return fmt.Errorf("metadata is not a regular file or exceeds 1 MiB")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("decode metadata: %w", err)
	}
	return nil
}

func writeNoReplace(path string, data []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tsp-tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(mode); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Link(tmp, path)
}

func copyNoReplace(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open artifact: %w", err)
	}
	defer in.Close()
	tmpFile, err := os.CreateTemp(filepath.Dir(dst), ".tsp-export-*")
	if err != nil {
		return fmt.Errorf("create export temporary file: %w", err)
	}
	tmp := tmpFile.Name()
	defer os.Remove(tmp)
	if err := tmpFile.Chmod(mode); err != nil {
		tmpFile.Close()
		return err
	}
	if _, err := io.Copy(tmpFile, in); err != nil {
		tmpFile.Close()
		return fmt.Errorf("copy artifact: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Link(tmp, dst); err != nil {
		return fmt.Errorf("create export without replacing existing file: %w", err)
	}
	return nil
}

func newID(prefix string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate storage ID: %w", err)
	}
	return prefix + "-" + hex.EncodeToString(b), nil
}

func validID(value, prefix string) bool {
	if len(value) != 34 || !strings.HasPrefix(value, prefix+"-") {
		return false
	}
	_, err := hex.DecodeString(value[2:])
	return err == nil
}

func validSessionID(value string) bool {
	if len(value) != 7 || value[0] != 'S' {
		return false
	}
	for _, c := range value[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func validModuleID(value string) bool {
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return false
	}
	for _, p := range parts {
		if p == "" || strings.ToLower(p) != p {
			return false
		}
		for _, r := range p {
			if unicode.IsSpace(r) {
				return false
			}
		}
	}
	return true
}

func validStatus(value string) bool {
	return value == "completed" || value == "failed" || value == "cancelled"
}

func validArtifactLocation(value string) bool {
	if filepath.IsAbs(filepath.FromSlash(value)) || filepath.ToSlash(filepath.Clean(filepath.FromSlash(value))) != value {
		return false
	}
	parts := strings.Split(value, "/")
	if len(parts) != 2 || parts[0] != "artifacts" {
		return false
	}
	ext := filepath.Ext(parts[1])
	return (ext == ".log" || ext == ".xml") && validID(strings.TrimSuffix(parts[1], ext), "A")
}
