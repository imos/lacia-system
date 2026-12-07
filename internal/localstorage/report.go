package localstorage

import "time"

type Report struct {
	Root       string    `json:"root"`
	MeasuredAt time.Time `json:"measured_at"`
	// Bytes is of the whole lacia, which the limit is for; LocalBytes is
	// of its local/.
	Bytes        int64    `json:"allocated_bytes"`
	LocalBytes   int64    `json:"local_allocated_bytes"`
	LimitGiB     float64  `json:"limit_gib"`
	ExceedsLimit bool     `json:"exceeds_limit"`
	Complete     bool     `json:"complete"`
	Errors       []string `json:"errors"`
	Entries      []Entry  `json:"entries"`
	// Kept are the places in the lacia that a cleaning must leave.
	Kept []Kept `json:"kept"`
}

type Kept struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Entry struct {
	Name            string   `json:"name"`
	Bytes           int64    `json:"allocated_bytes"`
	AgeDays         float64  `json:"age_days"`
	ReviewAfterDays int      `json:"review_after_days"`
	ReviewDue       bool     `json:"review_due"`
	Symlinks        []string `json:"symlinks"`
	// Keep, when set, says why the entry is not to be cleaned.
	Keep string `json:"keep,omitempty"`
}
