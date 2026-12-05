package legacylogger

import (
	gmw8 "github.com/Laisky/gin-middlewares/v8"
	log6 "github.com/Laisky/go-utils/v6/log"
)

func inject(legacy log6.Logger) {
	_ = gmw8.WithLogger(legacy)
}
