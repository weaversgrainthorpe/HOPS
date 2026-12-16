package database

import (
	"database/sql"
	"fmt"

	"github.com/weaversgrainthorpe/HOPS/internal/builtinicons"
)

func readIconCategories(tx *sql.Tx) (map[string]builtinicons.CategoryRow, error) {
	rows, err := tx.Query(`SELECT id, name, is_preset FROM icon_categories`)
	if err != nil {
		return nil, fmt.Errorf("failed to read the icon categories: %w", err)
	}
	defer rows.Close()
	out := map[string]builtinicons.CategoryRow{}
	for rows.Next() {
		var id string
		var c builtinicons.CategoryRow
		if err := rows.Scan(&id, &c.Name, &c.Preset); err != nil {
			return nil, fmt.Errorf("failed to read the icon categories: %w", err)
		}
		out[id] = c
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to read the icon categories: %w", err)
	}
	return out, nil
}

// readAppIconRows reads every icon row (yours too: an id a logo would take is then left alone).
func readAppIconRows(tx *sql.Tx) (map[string]builtinicons.OldAppIconRow, error) {
	rows, err := tx.Query(`SELECT id, name, icon, category_id, color, image_url, is_preset FROM icons`)
	if err != nil {
		return nil, fmt.Errorf("failed to check dashboard icons: %w", err)
	}
	defer rows.Close()
	out := map[string]builtinicons.OldAppIconRow{}
	for rows.Next() {
		var r builtinicons.OldAppIconRow
		var color, img sql.NullString
		if err := rows.Scan(&r.ID, &r.Name, &r.Icon, &r.Category, &color, &img, &r.Preset); err != nil {
			return nil, fmt.Errorf("failed to check dashboard icons: %w", err)
		}
		r.Color, r.ImageURL = color.String, img.String
		out[r.ID] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to check dashboard icons: %w", err)
	}
	return out, nil
}
