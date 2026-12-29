package database

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// Preserve the old tables until the operator explicitly retires the snapshot.
// ALTER, copy, verification and the version records are in the same transaction.
func stage(ctx context.Context, tx *sql.Tx) error {
	var bad string
	var ok bool
	if err := tx.QueryRowContext(ctx, `SELECT count(*)=14 FROM pg_class WHERE relnamespace='engine'::regnamespace AND relkind='r'`).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("unrecognized table set")
	}
	old, _ := files.ReadFile("migrations/001_initial.sql")
	text := strings.ReplaceAll(string(old), "engine", "engine_reference")
	if _, e := tx.ExecContext(ctx, text); e != nil {
		return e
	}
	if err := tx.QueryRowContext(ctx, `WITH shape AS (
 SELECT n.nspname AS ns,c.relname,a.attname,format_type(a.atttypid,a.atttypmod) typ,a.attnotnull,coalesce(pg_get_expr(d.adbin,a.attrelid),'') def
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace JOIN pg_attribute a ON a.attrelid=c.oid
 LEFT JOIN pg_attrdef d ON d.adrelid=c.oid AND d.adnum=a.attnum
 WHERE n.nspname IN ('engine_reference','engine') AND c.relkind='r' AND a.attnum>0 AND NOT a.attisdropped
 UNION ALL
 SELECT n.nspname,c.relname,conname,replace(pg_get_constraintdef(k.oid),quote_ident(n.nspname)||'.',''),k.convalidated,''
 FROM pg_constraint k JOIN pg_class c ON c.oid=k.conrelid JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname IN ('engine_reference','engine')
 ), diff AS (SELECT relname,attname,typ,attnotnull,def FROM shape GROUP BY 1,2,3,4,5 HAVING count(distinct ns)<>2)
 SELECT coalesce(min(relname||'.'||attname),'') FROM diff`).Scan(&bad); err != nil {
		return err
	}
	if bad != "" {
		return fmt.Errorf("incompatible legacy column %s", bad)
	}
	if _, err := tx.ExecContext(ctx, "SET LOCAL search_path=engine,pg_catalog; DROP SCHEMA engine_reference CASCADE; CREATE SCHEMA engine_previous"); err != nil {
		return err
	}
	for _, name := range []string{"products", "variants", "carts", "quotes", "orders", "attempts", "charges", "refunds"} {
		if _, e := tx.ExecContext(ctx, "ALTER TABLE engine."+name+" SET SCHEMA engine_previous"); e != nil {
			return e
		}
	}
	return nil
}

func convert(ctx context.Context, tx *sql.Tx) error {
	for _, name := range []string{"products", "variants", "quotes", "orders", "attempts", "charges"} {
		_, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO imported_ids
 SELECT shop,'%[1]s',id,CASE WHEN id~'^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$' AND count(*) OVER(PARTITION BY id)=1 THEN id::uuid
 ELSE md5(jsonb_build_array(shop,'%[1]s',id)::text)::uuid END FROM engine_previous.%[1]s`, name))
		if err != nil {
			return fmt.Errorf("map %s: %w", name, err)
		}
	}
	sqlText, _ := files.ReadFile("migrations/legacy.sql")
	_, e := tx.ExecContext(ctx, string(sqlText))
	return e
}
