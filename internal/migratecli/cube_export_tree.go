package migratecli

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// Cube files use anchored no-follow opens, including all parent components.
func readCubeTreeFile(path string, limit int) ([]byte, bool, error) {
	f, err := openStatusNoSymlinks(path)
	if errors.Is(err, unix.ENOENT) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("%w: cannot safely open cube artifact", ErrExportTreeStatus)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, false, fmt.Errorf("%w: cube artifact must be a regular file", ErrExportTreeStatus)
	}
	raw, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(raw) > limit || !utf8.Valid(raw) || len(strings.TrimSpace(string(raw))) == 0 {
		return nil, false, fmt.Errorf("%w: invalid cube artifact", ErrExportTreeStatus)
	}
	return raw, true, nil
}

func inspectCubeExportTree(tree string) (exportTreeKindStatus, error) {
	const kind = "cube-recipe-state"
	entry := exportTreeKindStatus{Kind: kind}
	for _, name := range []string{"quarantine.json", "import-result.json", "import-result-status.json"} {
		rel := filepath.ToSlash(filepath.Join(kind, name))
		limit := maxImportExportResultBytes
		if name == "quarantine.json" {
			limit = maxExportQuarantineBytes
		}
		raw, present, err := readCubeTreeFile(filepath.Join(tree, kind, name), limit)
		if err != nil {
			return entry, err
		}
		if !present {
			continue
		}
		artifact := exportTreeArtifactStatus{Present: true, Path: rel, SHA256: sha256Hex(raw)}
		switch name {
		case "quarantine.json":
			normalized, err := normalizeImportExportJSON(raw)
			if err != nil {
				return entry, fmt.Errorf("%w: invalid cube quarantine", ErrExportTreeStatus)
			}
			if _, err = quarantineExportJSON(kind, normalized); err != nil {
				return entry, fmt.Errorf("%w: invalid cube quarantine", ErrExportTreeStatus)
			}
			entry.Quarantine = artifact
		case "import-result.json":
			result, err := decodeImportExportStatusResult(kind, raw)
			if err != nil {
				return entry, fmt.Errorf("%w: invalid cube import result", ErrExportTreeStatus)
			}
			outcome, err := importResultOutcomeFromDecoded(kind, result)
			if err != nil {
				return entry, err
			}
			entry.ImportResult = artifact
			entry.ImportResultOutcome = &outcome
		case "import-result-status.json":
			var status importExportStatus
			if decodeStrictExportTreeStatusJSON(raw, &status, "cube import status") != nil || status.Format != importExportStatusFormat || !status.Present || status.Kind != kind || !entry.ImportResult.Present || status.ImportResultSHA256 != entry.ImportResult.SHA256 {
				return entry, fmt.Errorf("%w: invalid cube import status identity or checksum", ErrExportTreeStatus)
			}
			entry.ImportResultStatus = artifact
		}
	}
	return entry, nil
}

func validateRetainedCubeTree(c *exportTreeKindStatus) error {
	if c.Kind != "cube-recipe-state" || c.WipeKind || c.WipeQuarantine != nil || c.WipeQuarantineStatus != nil || c.WipeImportResult != nil || c.WipeImportResultStatus != nil || c.WipeImportResultOutcome != nil || (c.ImportResultOutcome != nil) != c.ImportResult.Present || (c.ImportResultStatus.Present && !c.ImportResult.Present) {
		return fmt.Errorf("%w: invalid cube status", ErrExportTreeStatus)
	}
	if c.ImportResultOutcome != nil && (c.ImportResultOutcome.Replaced || c.ImportResultOutcome.RowCount < 0) {
		return fmt.Errorf("%w: invalid cube outcome", ErrExportTreeStatus)
	}
	for _, a := range []struct {
		name  string
		value exportTreeArtifactStatus
	}{{"quarantine.json", c.Quarantine}, {"import-result.json", c.ImportResult}, {"import-result-status.json", c.ImportResultStatus}} {
		v := a.value
		if v.ScopeKey != "" || v.ScopeCount != 0 {
			return fmt.Errorf("%w: invalid cube scope", ErrExportTreeStatus)
		}
		if !v.Present {
			if v.Path != "" || v.SHA256 != "" {
				return fmt.Errorf("%w: absent cube artifact has metadata", ErrExportTreeStatus)
			}
			continue
		}
		b, err := hex.DecodeString(v.SHA256)
		if v.Path != "cube-recipe-state/"+a.name || err != nil || len(b) != 32 || strings.ToLower(v.SHA256) != v.SHA256 {
			return fmt.Errorf("%w: invalid cube artifact metadata", ErrExportTreeStatus)
		}
	}
	return nil
}
