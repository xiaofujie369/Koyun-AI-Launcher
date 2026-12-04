// Package proc starts programs inside a group that is killed as a whole.
//
// On Windows the group is a Job Object with KILL_ON_JOB_CLOSE: processes are
// created suspended, put in the job, then resumed, so no child can escape, and
// the job dies with the launcher even if the launcher is killed.
package proc

type Spec struct {
	Exe        string
	Args       []string
	Dir        string
	Env        []string // full environment, KEY=VALUE
	NewConsole bool     // console program: give it its own console window
	Title      string   // console window title
	// Loose: the program may start through a Microsoft Store alias and live
	// outside the job; the caller tracks its install folder with Group.Track.
	Loose bool
}
