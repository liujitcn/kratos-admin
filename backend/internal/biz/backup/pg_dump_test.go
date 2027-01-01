package backup

import (
	"bytes"
	"database/sql"
	"os"
	"strconv"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// TestPostgresSequenceRoundTrip 在独立模式恢复共享序列和未使用的序列，验证后续自增插入。
func TestPostgresSequenceRoundTrip(t *testing.T) {
	dsn := os.Getenv("KRATOS_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("设置 KRATOS_POSTGRES_TEST_DSN 指向独立 PostgreSQL 测试库后运行")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := "test_backup_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	ctx := t.Context()
	if _, err = db.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, cleanupErr := db.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE"); cleanupErr != nil {
			t.Error(cleanupErr)
		}
	}()
	for _, stmt := range []string{
		"CREATE TABLE " + schema + ".items (id BIGSERIAL PRIMARY KEY, payload JSONB, raw BYTEA)",
		"CREATE TABLE " + schema + ".history (LIKE " + schema + ".items INCLUDING ALL)",
		"CREATE TABLE " + schema + ".unused (id BIGSERIAL PRIMARY KEY)",
		"INSERT INTO " + schema + `.items (payload,raw) VALUES ('{"title":"Alice''s"}',decode('00ff','hex'))`,
		"SELECT setval('" + schema + ".items_id_seq', 41, true)",
	} {
		if _, err = db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err = DumpPostgres(ctx, db, PostgresDumpOptions{Schema: schema, IncludeSchema: true, IncludeData: true}, &buf); err != nil {
		t.Fatal(err)
	}
	if err = RestorePostgres(ctx, db, &buf); err != nil {
		t.Fatal(err)
	}
	var title, raw string
	err = db.QueryRowContext(ctx, "SELECT payload->>'title', encode(raw,'hex') FROM "+schema+".items WHERE id=1").Scan(&title, &raw)
	if err != nil || title != "Alice's" || raw != "00ff" {
		t.Fatalf("JSON 或二进制列未正确还原：%s %s %v", title, raw, err)
	}
	for _, tc := range []struct {
		table string
		want  int64
	}{{"items", 42}, {"history", 43}, {"unused", 1}} {
		var got int64
		err = db.QueryRowContext(ctx, "INSERT INTO "+schema+"."+tc.table+" DEFAULT VALUES RETURNING id").Scan(&got)
		if err != nil || got != tc.want {
			t.Fatalf("恢复后 %s 插入编号=%d，预期=%d，错误=%v", tc.table, got, tc.want, err)
		}
	}
}
