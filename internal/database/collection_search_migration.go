package database

import "fmt"

// applyCollectionsSearchName adds the folded-name column and backfills existing
// collections in Go, where Unicode case folding is available on every backend.
func applyCollectionsSearchName(db Database) error {
	statement := `ALTER TABLE collections ADD COLUMN search_name TEXT NOT NULL DEFAULT ''`
	if IsPostgresDriver(db.GetDriverName()) {
		statement = `ALTER TABLE collections ADD COLUMN IF NOT EXISTS search_name TEXT NOT NULL DEFAULT ''`
	}
	if _, err := db.Exec(statement); err != nil {
		return fmt.Errorf("add collections.search_name: %w", err)
	}
	rows, err := db.Query(`SELECT id, name FROM collections`)
	if err != nil {
		return fmt.Errorf("list collection names: %w", err)
	}
	type collectionName struct {
		id   int
		name string
	}
	collections := []collectionName{}
	for rows.Next() {
		var collection collectionName
		if err := rows.Scan(&collection.id, &collection.name); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan collection name: %w", err)
		}
		collections = append(collections, collection)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return fmt.Errorf("iterate collection names: %w", err)
	}
	for _, collection := range collections {
		if _, err := db.ExecWrite(`UPDATE collections SET search_name = ? WHERE id = ?`, FoldSearchText(collection.name), collection.id); err != nil {
			return fmt.Errorf("backfill collection %d search name: %w", collection.id, err)
		}
	}
	return nil
}
