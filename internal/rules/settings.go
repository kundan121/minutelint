package rules

// Settings are the tunable thresholds some rules use. They come from the
// settings: block of .minutelint.yml.
type Settings struct {
	// MatrixMaxJobs is the largest matrix ML007 accepts on push/pull_request.
	MatrixMaxJobs int
	// MaxTimeoutMinutes is the largest timeout-minutes ML010 accepts on a
	// GitHub-hosted runner.
	MaxTimeoutMinutes int
	// ScheduleMinInterval is the shortest gap, in minutes, between scheduled
	// runs that ML008 accepts.
	ScheduleMinInterval int
	// FixTimeoutMinutes is the timeout-minutes value minutelint fix adds for
	// ML001.
	FixTimeoutMinutes int
}

// DefaultSettings returns the built-in thresholds.
func DefaultSettings() Settings {
	return Settings{
		MatrixMaxJobs:       12,
		MaxTimeoutMinutes:   120,
		ScheduleMinInterval: 15,
		FixTimeoutMinutes:   30,
	}
}
