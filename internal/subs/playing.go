package subs

// Playing is a subtitle of a file, for who plays it.
type Playing struct {
	Key      string // of core.SubtitleItem
	Lang     string
	Name     string // what tells it apart from others in its language
	Label    string // its language and what tells it apart, without where it comes from; "" for a track
	Source   string // of core.SubtitleItem
	Forced   bool
	Embedded bool   // a track inside the video
	Tags     string // TagsIn, TagsMaybe, TagsOut, or "" without anything to take out
	Rank     int    // the highest in a language is on when nobody chose one
	Version  int64  // another one after the file changed
}

// Whether a subtitle has what is for the hearing-impaired in it, or had it.
const (
	TagsIn    = "in"
	TagsMaybe = "maybe" // nobody has read it yet
	TagsOut   = "out"
)
