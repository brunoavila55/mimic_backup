package models

import (
	"time"

	"gorm.io/gorm/logger"
)

// NewLogger reports failed and slow statements without their values, which
// include whole device configurations and passwords.
func NewLogger(w logger.Writer) logger.Interface {
	return logger.New(w, logger.Config{
		SlowThreshold: time.Second, LogLevel: logger.Warn,
		ParameterizedQueries: true, IgnoreRecordNotFoundError: true,
	})
}
