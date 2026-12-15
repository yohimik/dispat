package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	measurement "github.com/yohimik/dispat/tools/internal/executionmeasurement"
)

const (
	retainedEvidencePathErrorFormat    = "build evidence %s is not a retained relative path"
	retainedEvidenceRegularErrorFormat = "build evidence %s is not a regular file"
	retainedEvidenceDigestErrorFormat  = "retained build evidence digest differs for %s"
	retainedEvidenceParentPath         = ".."
	retainedEvidenceParentPrefix       = "../"
)

// verifyRetainedEvidence holds a record to the files it names: every evidence
// entry is a regular file inside the cell folder whose digest is the one the
// record carries.
func verifyRetainedEvidence(root string, record *measurement.Measurement) error {
	for _, entry := range record.Trial.Evidence {
		if entry.Path == "" || filepath.IsAbs(entry.Path) || filepath.Clean(entry.Path) != entry.Path ||
			entry.Path == retainedEvidenceParentPath || strings.HasPrefix(entry.Path, retainedEvidenceParentPrefix) {
			return fmt.Errorf(retainedEvidencePathErrorFormat, entry.ID)
		}
		path := filepath.Join(root, entry.Path)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf(retainedEvidenceRegularErrorFormat, entry.ID)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		digest := sha256.Sum256(content)
		if hex.EncodeToString(digest[:]) != entry.SHA256 {
			return fmt.Errorf(retainedEvidenceDigestErrorFormat, entry.ID)
		}
	}
	return nil
}
