package godexer

import (
	"time"
)

//nolint:gochecknoinits // init is used for automatic command registration
func init() {
	RegisterCommand("sleep", NewSleepCommand)
}

func NewSleepCommand(ectx *ExecutorContext) Command {
	return &SleepCommand{
		BaseCommand: BaseCommand{
			Ectx: ectx,
		},
	}
}

type SleepCommand struct {
	BaseCommand
	Seconds int
}

func (s *SleepCommand) Execute(_ map[string]any) error {
	s.Ectx.Logger.Infof("Sleeping for %d seconds", s.Seconds)
	return SleepContext(s.Ectx.Context(), time.Duration(s.Seconds)*time.Second, TimeSleep)
}
