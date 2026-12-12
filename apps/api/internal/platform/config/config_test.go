package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadDotenvAndEnvironmentPrecedence(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PORT", "9090")
	t.Setenv("TICKET_DOCUMENTS_BUCKET", "quevo-uat-documents")
	t.Setenv("DATABASE_URL", "")
	if err := os.Unsetenv("DATABASE_URL"); err != nil {
		t.Fatal(err)
	}
	contents := "PORT=8081\nDATABASE_URL=postgres://example/test\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 9090 || cfg.DatabaseURL != "postgres://example/test" || cfg.TicketDocumentsBucket != "quevo-uat-documents" {
		t.Fatal("configuration did not use .env values and environment precedence")
	}
}

func TestValidBucketName(t *testing.T) {
	for _, name := range []string{"quevo-uat-documents", "quevo-prod-documents"} {
		if !validBucketName(name) {
			t.Errorf("valid bucket name rejected: %q", name)
		}
	}
	for _, name := range []string{"", "gs://quevo-uat-documents", "Quevo-Bucket", "-invalid", "invalid-", "a"} {
		if validBucketName(name) {
			t.Errorf("invalid bucket name accepted: %q", name)
		}
	}
}
