package sftp

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"mimic/internal/models"
	"mimic/internal/testutil"

	"golang.org/x/crypto/ssh"
)

func publicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	key, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	public, err := ssh.NewPublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return public
}

func TestVerifyHostKeyRejectsMismatch(t *testing.T) {
	trusted := publicKey(t)
	settings := &models.SftpSettings{HostFingerprint: ssh.FingerprintSHA256(trusted)}
	service := &SftpService{}
	callback := service.verifyHostKey(settings)

	if err := callback("host", nil, trusted); err != nil {
		t.Fatalf("trusted host key was rejected: %v", err)
	}
	if err := callback("host", nil, publicKey(t)); err == nil {
		t.Fatal("mismatched host key should be rejected")
	}
}

func TestVerifyHostKeyRequiresPersistentTOFU(t *testing.T) {
	service := &SftpService{}
	callback := service.verifyHostKey(&models.SftpSettings{})
	if err := callback("host", nil, publicKey(t)); err == nil {
		t.Fatal("first-use trust without persistence should fail closed")
	}
}

func TestExportNameNeverRepeats(t *testing.T) {
	a := &models.NodeBackup{Node: models.Node{Name: "SP 01"}}
	b := &models.NodeBackup{Node: models.Node{Name: "SP.01/.."}}
	a.ID, b.ID = 1, 2
	if exportName(a) == exportName(b) || strings.ContainsAny(exportName(b), "/ ") {
		t.Fatal(exportName(a), exportName(b))
	}
}

func TestSaveStatusKeepsConcurrentSettings(t *testing.T) {
	db := testutil.Database(t, &models.SftpSettings{})
	old := models.SftpSettings{Host: "old.example.com", Port: 22}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	db.Model(&models.SftpSettings{}).Where("id = ?", old.ID).Update("host", "new.example.com")
	old.LastExportStatus = "success"
	if err := (&SftpService{DB: db}).SaveStatus(&old); err != nil {
		t.Fatal(err)
	}
	var got models.SftpSettings
	db.First(&got, old.ID)
	if got.Host != "new.example.com" || got.LastExportStatus != "success" {
		t.Fatalf("got %+v", got)
	}
}
