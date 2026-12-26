// Package pgjson reads the JSON that PostgreSQL makes of a row.
package pgjson

import (
	"encoding/json"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5"
)

// Read reads one value into v, with each time in UTC. PostgreSQL writes a time into JSON in the zone of the connection, and the
// API, the published file and the comparison of two versions must not depend on that.
func Read(raw []byte, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return err
	}
	utc(reflect.ValueOf(v))
	return nil
}

// Row reads a row that is one value, for pgx.CollectRows.
func Row[T any](row pgx.CollectableRow) (v T, err error) {
	var raw []byte
	if err = row.Scan(&raw); err == nil {
		err = Read(raw, &v)
	}
	return v, err
}

func utc(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			utc(v.Elem())
		}
	case reflect.Slice, reflect.Array:
		if k := v.Type().Elem().Kind(); k != reflect.Struct && k != reflect.Pointer {
			return
		}
		for i := range v.Len() {
			utc(v.Index(i))
		}
	case reflect.Struct:
		if at, ok := v.Interface().(time.Time); ok {
			if v.CanSet() && !at.IsZero() {
				v.Set(reflect.ValueOf(at.UTC()))
			}
			return
		}
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				utc(v.Field(i))
			}
		}
	}
}
