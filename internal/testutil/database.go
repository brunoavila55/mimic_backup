// Package testutil provides isolated PostgreSQL schemas for integration tests.
package testutil

import (
	"fmt"
	"os"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func Database(t *testing.T, models ...any) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("MIMIC_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set MIMIC_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	if os.Getenv("SECRET_KEY") == "" {
		t.Setenv("SECRET_KEY", "only-for-tests-only-for-tests-32")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("security_test_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.Open(dsn+" search_path="+schema), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool, _ := db.DB()
		if pool != nil {
			pool.Close()
		}
		admin.Exec("DROP SCHEMA " + schema + " CASCADE")
		pool, _ = admin.DB()
		if pool != nil {
			pool.Close()
		}
	})
	if err := db.AutoMigrate(models...); err != nil {
		t.Fatal(err)
	}
	return db
}
