package runtime

type resourceProcess struct {
	pid      int
	parent   int
	group    int
	name     string
	root     bool
	identity string
	cpuNS    uint64
	rss      uint64
	cpuValid bool
	rssValid bool
}
