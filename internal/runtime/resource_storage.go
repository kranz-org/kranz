package runtime

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kranz-org/kranz/internal/resource"
)

const (
	resourceStorageLimit = 64 << 20
	resourceSegmentLimit = 4 << 20
	resourceMemoryLimit  = 1_500_000
)

type resourceStorage struct {
	directory  string
	file       *os.File
	compressor *gzip.Writer
	hour       int64
	size       int64
}

func runtimeResourceStorage(metadata SessionMetadata) *resourceStorage {
	base, err := os.UserCacheDir()
	if err != nil {
		return &resourceStorage{}
	}
	directory := filepath.Clean(metadata.Directory)
	if canonical, err := filepath.EvalSymlinks(directory); err == nil {
		directory = canonical
	}
	if goruntime.GOOS == "windows" {
		directory = strings.ToLower(directory)
	}
	identity := sha256.Sum256([]byte(metadata.Name + "\x00" + directory))
	return &resourceStorage{directory: filepath.Join(base, "kranz", "resource-history", fmt.Sprintf("%x", identity[:16]))}
}

func (s *resourceStorage) files() ([]string, error) {
	if s.directory == "" {
		return nil, os.ErrInvalid
	}
	if err := ensureOwnedDirectory(filepath.Dir(s.directory)); err != nil {
		return nil, err
	}
	if err := ensureOwnedDirectory(s.directory); err != nil {
		return nil, err
	}
	paths, err := filepath.Glob(filepath.Join(s.directory, "*.jsonl.gz"))
	slices.Sort(paths)
	return paths, err
}

func resourceFileHour(path string) (int64, error) {
	hour, _, _ := strings.Cut(filepath.Base(path), "-")
	return strconv.ParseInt(hour, 10, 64)
}

func (s *resourceStorage) load(consume func(resourceFrame)) string {
	paths, err := s.files()
	if err != nil {
		return "History storage unavailable"
	}
	if !s.prune(paths, time.Now(), 0) {
		return "History retention could not be updated"
	}
	cutoff := time.Now().Add(-resource.Retention).UnixNano()
	var problem string
	for _, path := range paths {
		hour, err := resourceFileHour(path)
		if err != nil || hour+3600 < cutoff/int64(time.Second) {
			continue
		}
		file, err := os.Open(path)
		if os.IsNotExist(err) {
			continue // pruned for size
		}
		if err != nil {
			problem = "Some history could not be read"
			continue
		}
		reader, err := gzip.NewReader(file)
		if err != nil {
			_ = file.Close()
			problem = "Some history could not be read"
			continue
		}
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 64*1024), resourceSegmentLimit)
		for scanner.Scan() {
			var frame resourceFrame
			if json.Unmarshal(scanner.Bytes(), &frame) != nil {
				problem = "Some history could not be read"
				continue
			}
			if frame.At >= cutoff {
				consume(frame)
			}
		}
		if scanner.Err() != nil {
			problem = "Some history could not be read"
		}
		_ = reader.Close()
		_ = file.Close()
	}
	return problem
}

func (s *resourceStorage) append(frame resourceFrame) string {
	data, err := json.Marshal(frame)
	if err != nil || len(data)+1 > resourceSegmentLimit {
		return "Sample could not be recorded"
	}
	data = append(data, '\n')
	hour := time.Unix(0, frame.At).Truncate(time.Hour).Unix()
	if s.file == nil || s.hour != hour || s.size+int64(len(data))+256 > resourceSegmentLimit {
		s.close()
		paths, err := s.files()
		if err != nil || !s.prune(paths, time.Unix(0, frame.At), resourceSegmentLimit) {
			return "History storage unavailable"
		}
		// Use a fresh segment for each supervisor, so the incomplete tail of a
		// previous process can never consume a new process's first record.
		prefix := fmt.Sprintf("%012d-%019d-*.jsonl.gz", hour, frame.At)
		file, err := os.CreateTemp(s.directory, prefix)
		if err != nil {
			return "History storage unavailable"
		}
		compressor, err := gzip.NewWriterLevel(file, gzip.BestSpeed)
		if err != nil {
			_ = file.Close()
			return "History storage unavailable"
		}
		s.file, s.compressor, s.hour, s.size = file, compressor, hour, 0
	}
	_, err = s.compressor.Write(data)
	if err == nil {
		// A complete line is readable after an unclean exit, even when the
		// compressor has yet to emit the segment trailer.
		err = s.compressor.Flush()
	}
	if err == nil {
		s.size, err = s.file.Seek(0, 1)
	}
	if err != nil {
		s.close()
		return "Sample could not be recorded"
	}
	return ""
}

func (s *resourceStorage) prune(paths []string, now time.Time, reserved int64) bool {
	cutoff := now.Add(-resource.Retention).Unix()
	type segment struct {
		path string
		size int64
	}
	kept := make([]segment, 0, len(paths))
	total := reserved
	ok := true
	for _, path := range paths {
		hour, err := resourceFileHour(path)
		if err != nil {
			continue
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			ok = false
			continue
		}
		if s.file != nil && s.file.Name() == path {
			total += info.Size()
			continue
		}
		if hour+3600 <= cutoff {
			ok = os.Remove(path) == nil && ok
			continue
		}
		kept = append(kept, segment{path, info.Size()})
		total += info.Size()
	}
	for _, entry := range kept {
		if total <= resourceStorageLimit {
			break
		}
		ok = os.Remove(entry.path) == nil && ok
		total -= entry.size
	}
	return ok
}

func (s *resourceStorage) close() {
	if s.file != nil {
		_ = s.compressor.Close()
		_ = s.file.Close()
		s.file = nil
	}
}

type resourceFrameSize struct {
	at    int64
	count int
}

func (m *resourceMonitor) addFrame(frame resourceFrame) {
	size := 0
	for _, update := range frame.Updates {
		series := m.series[update.Key]
		if series == nil {
			series = &resourceSeries{}
			m.series[update.Key] = series
		}
		series.resourceSeriesInfo = update.resourceSeriesInfo
		series.readings = append(series.readings, update.Readings...)
		series.events = append(series.events, update.Events...)
		size += len(update.Readings) + len(update.Events)
		if !m.runs[update.Key] && (slices.ContainsFunc(update.Readings, func(r resourceReading) bool { return r.Flags&resourceActive != 0 }) ||
			slices.ContainsFunc(update.Events, func(e resource.Event) bool { return e.Kind == "start" || e.Kind == "restart" })) {
			m.runs[update.Key] = true
		}
	}
	m.resourceSize += size
	m.frames = append(m.frames, resourceFrameSize{frame.At, size})
}

func (m *resourceMonitor) trim(cutoff int64) {
	removed := 0
	for _, frame := range m.frames {
		if frame.at >= cutoff && m.resourceSize <= resourceMemoryLimit {
			break
		}
		m.resourceSize -= frame.count
		cutoff = max(cutoff, frame.at+1)
		removed++
	}
	if removed == 0 {
		return
	}
	m.frames = m.frames[removed:]
	for key, series := range m.series {
		reads, _ := slices.BinarySearchFunc(series.readings, cutoff, func(r resourceReading, c int64) int {
			if r.End < c {
				return -1
			}
			return 1
		})
		events, _ := slices.BinarySearchFunc(series.events, cutoff, func(e resource.Event, c int64) int {
			if e.At.UnixNano() < c {
				return -1
			}
			return 1
		})
		series.readings = series.readings[reads:]
		series.events = series.events[events:]
		if !m.currentKeys[key] && len(series.readings) == 0 && len(series.events) == 0 {
			delete(m.series, key)
			delete(m.runs, key)
		}
	}
}
