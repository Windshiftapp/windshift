// Command schema builds a local D1 baseline from a fresh native Windshift install.
// It accepts no source database, so an operator's data cannot enter the export.
package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"windshift/internal/database"
	"windshift/internal/operatorcontrols"
)

func main() {
	dir := flag.String("dir", ".cloudflare/migrations", "output directory for the local D1 baseline")
	policyFile := flag.String("operator-policy", "", "local operator controls JSON file")
	flag.Parse()
	if *policyFile != "" {
		if err := exportPolicy(*policyFile); err != nil {
			log.Fatal(err)
		}
	}
	if err := generate(*dir); err != nil {
		log.Fatal(err)
	}
}

// Keep local file access and validation on the host. Only the validated policy
// goes to the launcher on stdout, never into a migration or the asset tree.
func exportPolicy(path string) error {
	policy, err := operatorcontrols.Load(path)
	if err != nil {
		return err
	}
	if policy.Imports != nil {
		return fmt.Errorf("host directory import admission is unavailable in Workers")
	}
	if mail := policy.Mail; mail != nil {
		if mail.Username != "" || mail.Password != "" {
			return fmt.Errorf("local email capture does not accept SMTP credentials")
		}
		if mail.Mode == "managed" && (mail.Host != "mail.example.invalid" || mail.Port != 587) {
			return fmt.Errorf("managed local email requires mail.example.invalid:587")
		}
	}
	return json.NewEncoder(os.Stdout).Encode(policy)
}

func generate(dir string) error {
	db, err := database.NewSQLiteDB("file:windshift-baseline?mode=memory&cache=shared")
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	if err := db.Initialize(); err != nil {
		return err
	}
	if err := database.ValidateCanonicalSchemaCheckpoint(db); err != nil {
		return err
	}

	// SQLite owns the backing tables for virtual tables such as items_fts.
	objects, err := db.Query(`
		SELECT s.type, s.name, s.sql
		FROM sqlite_schema s
		WHERE s.sql IS NOT NULL AND s.name NOT GLOB 'sqlite_*'
			AND s.name NOT IN (SELECT name FROM pragma_table_list WHERE type = 'shadow')
		ORDER BY CASE s.type WHEN 'table' THEN 1 WHEN 'index' THEN 2 WHEN 'view' THEN 3 ELSE 4 END, s.rowid`)
	if err != nil {
		return err
	}
	defer func() { _ = objects.Close() }()

	var migration, triggers bytes.Buffer
	migration.WriteString("PRAGMA defer_foreign_keys = ON;\n")
	var tables []string
	counts := make(map[string]int)
	for objects.Next() {
		var kind, name, ddl string
		if err := objects.Scan(&kind, &name, &ddl); err != nil {
			return err
		}
		counts[kind]++
		if kind == "trigger" {
			triggers.WriteString(ddl + ";\n")
			continue
		}
		migration.WriteString(ddl + ";\n")
		if kind == "table" && !strings.HasPrefix(ddl, "CREATE VIRTUAL TABLE") {
			tables = append(tables, name)
		}
	}
	if err := objects.Err(); err != nil {
		return err
	}

	for _, table := range tables {
		if err := dumpDefaults(db.GetDB(), &migration, table); err != nil {
			return fmt.Errorf("export %s: %w", table, err)
		}
	}
	migration.Write(triggers.Bytes())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(dir+"/0001_windshift.sql", migration.Bytes(), 0o600); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Windshift baseline %s: %d tables, %d indexes, %d triggers, %d views\n",
		database.CanonicalSchemaCheckpointVersion, counts["table"], counts["index"], counts["trigger"], counts["view"])
	return nil
}

// dumpDefaults uses SQLite's own literal formatting for NULL, text, numbers and blobs.
func dumpDefaults(db *sql.DB, out *bytes.Buffer, table string) error {
	var name, columns, selectSQL string
	err := db.QueryRow(`
		SELECT printf('"%w"', ?1),
		       group_concat(printf('"%w"', name) ORDER BY cid),
		       printf('SELECT %s FROM "%w"', group_concat(printf('quote("%w")', name) ORDER BY cid), ?1)
		FROM pragma_table_info(?1)`, table).Scan(&name, &columns, &selectSQL)
	if err != nil {
		return err
	}
	rows, err := db.Query(selectSQL)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	names, err := rows.Columns()
	if err != nil {
		return err
	}
	literals := make([]string, len(names))
	dest := make([]any, len(names))
	for i := range dest {
		dest[i] = &literals[i]
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		fmt.Fprintf(out, "INSERT INTO %s(%s) VALUES (%s);\n", name, columns, strings.Join(literals, ","))
	}
	return rows.Err()
}
