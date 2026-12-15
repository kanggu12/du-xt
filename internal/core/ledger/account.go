package ledger

// Kind names one place the bytes of a filesystem can be.
type Kind string

const (
	// Visible: files and folders a path leads to.
	Visible Kind = "visible"
	// DeletedOpen: deleted files a running program still holds open.
	DeletedOpen Kind = "deleted-open"
)

// Line is one entry of an account: a kind of place, and what was found there.
type Line struct {
	Kind Kind
	Size Bytes
}

// Account sets what was found against what the filesystem itself reports, as
// df shows it. The same shape serves a total and a change: "used now", or
// "grew in the last ten seconds".
type Account struct {
	// Reported is the filesystem's own number.
	Reported int64
	// Found is what duxt found, by kind.
	Found []Line
}

// Total adds up what was found.
func (a Account) Total() Bytes {
	var sum Bytes
	for _, l := range a.Found {
		sum = sum.Plus(l.Size)
	}
	return sum
}

// Unexplained is the part of the reported number that nothing found accounts
// for. The output shows it next to the answer. A large one means that something
// was missed. A negative one means that something was counted twice, or that
// the filesystem changed between the two readings.
func (a Account) Unexplained() Bytes { return Exactly(a.Reported).Minus(a.Total()) }
