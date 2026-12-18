package main

import (
	"fmt"

	"github.com/nostreka/tasks/internal/config"
	"github.com/nostreka/tasks/internal/db"
)

func validateFederationStartupConfig(cfg *config.DaemonConfig) error {
	for i, mapping := range cfg.Federation.Projects {
		if err := db.ValidateTokenActor(mapping.Actor); err != nil {
			return fmt.Errorf("federation.project[%d].actor: %w", i, err)
		}
	}
	return nil
}
