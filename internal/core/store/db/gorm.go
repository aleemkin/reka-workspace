package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"reflect"

	"github.com/aleemkin/reka/internal/platform/telemetry"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"
)

// OpenORM shares the existing connection pool. Schema changes remain numbered SQL
// migrations. Queries never log SQL values, note text, tokens or payment data.
func OpenORM(conn gorm.ConnPool) (*gorm.DB, error) {
	query, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{
		SkipDefaultTransaction: true,
		DisableAutomaticPing:   true,
		Logger:                 logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, err
	}
	return query, instrument(query)
}

// Trace operations without attaching query text, bind values or model contents.
func instrument(query *gorm.DB) error {
	before := func(tx *gorm.DB) {
		parent := tx.Statement.Context
		ctx, finish := telemetry.Start(parent, "db.query")
		tx.Statement.Context = ctx
		tx.InstanceSet("reka.finish", func(err error) { finish(err); tx.Statement.Context = parent })
	}
	after := func(tx *gorm.DB) {
		if value, ok := tx.InstanceGet("reka.finish"); ok {
			value.(func(error))(tx.Error)
		}
	}
	for _, register := range []func(string, func(*gorm.DB)) error{
		query.Callback().Create().Before("*").Register, query.Callback().Query().Before("*").Register,
		query.Callback().Update().Before("*").Register, query.Callback().Delete().Before("*").Register,
		query.Callback().Row().Before("*").Register, query.Callback().Raw().Before("*").Register,
	} {
		if err := register("reka.start", before); err != nil {
			return err
		}
	}
	for _, register := range []func(string, func(*gorm.DB)) error{
		query.Callback().Create().After("*").Register, query.Callback().Query().After("*").Register,
		query.Callback().Update().After("*").Register, query.Callback().Delete().After("*").Register,
		query.Callback().Row().After("*").Register, query.Callback().Raw().After("*").Register,
	} {
		if err := register("reka.finish", after); err != nil {
			return err
		}
	}
	return nil
}

// One preserves database/sql's missing-row contract for callers.
func One[T any](query *gorm.DB) (*T, error) {
	var value T
	err := query.Take(&value).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = sql.ErrNoRows
	}
	if err != nil {
		return nil, err
	}
	return &value, nil
}

// Optional preserves repositories whose missing-row result is nil, nil.
func Optional[T any](query *gorm.DB) (*T, error) {
	value, err := One[T](query)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return value, err
}

// Existing schemas store flags as BIGINT, while API models expose JSON booleans.
// The serializer preserves both contracts without a data migration.
type flagSerializer struct{}

func init() { schema.RegisterSerializer("flag", flagSerializer{}) }
func (flagSerializer) Scan(ctx context.Context, field *schema.Field, dst reflect.Value, value any) error {
	if value == nil {
		return field.Set(ctx, dst, false)
	}
	flag, err := driver.Bool.ConvertValue(value)
	if err != nil {
		return err
	}
	return field.Set(ctx, dst, flag)
}
func (flagSerializer) Value(_ context.Context, _ *schema.Field, _ reflect.Value, value any) (any, error) {
	if value == true {
		return int64(1), nil
	}
	return int64(0), nil
}
