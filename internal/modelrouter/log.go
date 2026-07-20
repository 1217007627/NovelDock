package modelrouter

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"deepseek-orca/internal/config"
)

// Store persists task records as daily JSONL files under router-logs/.
type Store struct {
	mu   sync.Mutex
	dir  string
	seq  atomic.Uint64
	day  string
	file *os.File
}

func LogDir() string {
	base := config.MemoryUserDir()
	if base == "" {
		return ""
	}
	return filepath.Join(base, "router-logs")
}

func NewStore(dir string) *Store {
	if dir == "" {
		dir = LogDir()
	}
	s := &Store{dir: dir}
	s.seq.Store(uint64(time.Now().UnixNano() % 100000))
	return s
}

func (s *Store) NewTaskID() string {
	n := s.seq.Add(1)
	return fmt.Sprintf("R%s%04d", time.Now().Format("20060102"), n%10000)
}

func (s *Store) Append(rec TaskRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" {
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	day := time.Now().Format("2006-01-02")
	if s.file == nil || s.day != day {
		if s.file != nil {
			_ = s.file.Close()
			s.file = nil
		}
		path := filepath.Join(s.dir, day+".jsonl")
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		s.file = f
		s.day = day
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = s.file.Write(append(raw, '\n'))
	return err
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.file != nil {
		err := s.file.Close()
		s.file = nil
		return err
	}
	return nil
}

// ListFilter selects task records for the call-log UI.
type ListFilter struct {
	Since        time.Time
	Until        time.Time
	Project      string
	Session      string
	Source       string
	Difficulty   string
	FinalModel   string
	Result       string
	AutoSwitch   *bool
	CostType     string
	IncludeHealth bool
	Limit        int
}

// List reads recent JSONL files (newest first) and applies the filter.
func (s *Store) List(f ListFilter) ([]TaskRecord, error) {
	if s.dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		files = append(files, filepath.Join(s.dir, e.Name()))
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	var out []TaskRecord
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		lines := strings.Split(string(raw), "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			line := strings.TrimSpace(lines[i])
			if line == "" {
				continue
			}
			var rec TaskRecord
			if err := json.Unmarshal([]byte(line), &rec); err != nil {
				continue
			}
			if !matchFilter(rec, f) {
				continue
			}
			out = append(out, rec)
			if len(out) >= limit {
				return out, nil
			}
		}
	}
	return out, nil
}

func matchFilter(rec TaskRecord, f ListFilter) bool {
	if !f.IncludeHealth && rec.CallType == CallHealth {
		return false
	}
	if !f.Since.IsZero() && rec.StartedAt.Before(f.Since) {
		return false
	}
	if !f.Until.IsZero() && rec.StartedAt.After(f.Until) {
		return false
	}
	if f.Project != "" && rec.Project != f.Project {
		return false
	}
	if f.Session != "" && rec.Session != f.Session {
		return false
	}
	if f.Source != "" && string(rec.Source) != f.Source {
		return false
	}
	if f.Difficulty != "" && string(rec.Difficulty) != f.Difficulty {
		return false
	}
	if f.FinalModel != "" && rec.FinalRef != f.FinalModel {
		return false
	}
	if f.Result != "" && rec.Result != f.Result {
		return false
	}
	if f.AutoSwitch != nil && rec.AutoSwitched != *f.AutoSwitch {
		return false
	}
	if f.CostType != "" && string(rec.FinalCostType) != f.CostType {
		return false
	}
	return true
}

// Stats aggregates counters for the call-log dashboard.
type Stats struct {
	UserTasks       int `json:"user_tasks"`
	ModelCalls      int `json:"model_calls"`
	VisibleReplies  int `json:"visible_replies"`
	Billable        int `json:"billable"`
	FreeCalls       int `json:"free_calls"`
	LowCalls        int `json:"low_calls"`
	HighCalls       int `json:"high_calls"`
	AutoSwitchTasks int `json:"auto_switch_tasks"`
	SwitchSuccess   int `json:"switch_success"`
	AllFailed       int `json:"all_failed"`
	LightTasks      int `json:"light_tasks"`
	MediumTasks     int `json:"medium_tasks"`
	HeavyTasks      int `json:"heavy_tasks"`
	LightFreeDone   int `json:"light_free_done"`
	MediumLowDone   int `json:"medium_low_done"`
	HeavyPrimaryOK  int `json:"heavy_primary_ok"`
}

func (s *Store) ComputeStats(limit int) (Stats, error) {
	recs, err := s.List(ListFilter{Limit: limit, IncludeHealth: false})
	if err != nil {
		return Stats{}, err
	}
	var st Stats
	for _, r := range recs {
		st.UserTasks++
		st.ModelCalls += r.ModelCalls
		st.VisibleReplies += r.VisibleReply
		st.Billable += r.Billable
		if r.AutoSwitched {
			st.AutoSwitchTasks++
			if r.Result == "success" {
				st.SwitchSuccess++
			}
		}
		if r.Result == "failure" {
			st.AllFailed++
		}
		switch r.Difficulty {
		case Light:
			st.LightTasks++
			if r.Result == "success" && r.FinalCostType == CostFree {
				st.LightFreeDone++
			}
		case Medium:
			st.MediumTasks++
			if r.Result == "success" && r.FinalCostType == CostLow {
				st.MediumLowDone++
			}
		case Heavy:
			st.HeavyTasks++
			if r.Result == "success" && !r.AutoSwitched {
				st.HeavyPrimaryOK++
			}
		}
		for _, a := range r.Attempts {
			switch a.CostType {
			case CostFree:
				st.FreeCalls++
			case CostLow:
				st.LowCalls++
			case CostHigh:
				st.HighCalls++
			}
		}
	}
	return st, nil
}
