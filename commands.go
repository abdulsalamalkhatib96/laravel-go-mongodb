package mongodb

import (
	"context"
	"flag"
	"fmt"

	"go.laravel.com/console"
)

type migrationCommand struct {
	operation  string
	root       *Service
	migrations map[string][]Migration
	connection string
	steps      int
	confirm    bool
}

func (c *migrationCommand) Name() string { return "mongodb:" + c.operation }

func (c *migrationCommand) Description() string {
	switch c.operation {
	case "migrate":
		return "Apply registered MongoDB migrations"
	case "status":
		return "Show MongoDB migration history"
	default:
		return "Roll back MongoDB migrations"
	}
}

func (c *migrationCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&c.connection, "connection", "default", "Named MongoDB connection")
	if c.operation == "rollback" {
		flags.IntVar(&c.steps, "steps", 1, "Number of migrations to reverse")
		flags.BoolVar(&c.confirm, "confirm", false, "Confirm rollback may destroy data")
	}
}

func (c *migrationCommand) Run(ctx context.Context, out *console.Console) error {
	connection := c.connection
	if connection == "" {
		connection = "default"
	}
	list, registered := c.migrations[connection]
	if !registered {
		return fmt.Errorf("mongodb: no migrations registered for %q", connection)
	}
	s, err := c.root.Connection(connection)
	if err != nil {
		return err
	}
	m, err := NewMigrator(s, list...)
	if err != nil {
		return err
	}
	switch c.operation {
	case "migrate":
		return m.Up(ctx)
	case "status":
		records, err := m.Status(ctx)
		if err != nil {
			return err
		}
		for _, record := range records {
			out.Line(fmt.Sprintf("%s  %s", record.ID, record.State))
		}
		return nil
	case "rollback":
		if !c.confirm {
			return fmt.Errorf("mongodb: rollback requires --confirm")
		}
		return m.Rollback(ctx, c.steps)
	default:
		return ErrInvalidQuery
	}
}
