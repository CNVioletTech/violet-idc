package cron

import (
	"sort"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/robfig/cron/v3"
)

type Scheduler struct {
	cron *cron.Cron
	jobs map[string]cron.EntryID
	// specs 保留每个任务的 cron 表达式：robfig 的 Entry 只暴露 Schedule 接口，
	// 拿不回原始表达式，而后台要把它显示给运维看。
	specs map[string]string
	mu    sync.RWMutex
}

func New() *Scheduler {
	return &Scheduler{
		cron:  cron.New(cron.WithSeconds()),
		jobs:  make(map[string]cron.EntryID),
		specs: make(map[string]string),
	}
}

func (s *Scheduler) AddJob(name, spec string, fn func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, err := s.cron.AddFunc(spec, func() {
		defer func() {
			if r := recover(); r != nil {
				hlog.Errorf("定时任务 [%s] panic: %v", name, r)
			}
		}()
		fn()
	})
	if err != nil {
		return err
	}
	s.jobs[name] = id
	s.specs[name] = spec
	return nil
}

func (s *Scheduler) RemoveJob(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.jobs[name]; ok {
		s.cron.Remove(id)
		delete(s.jobs, name)
		delete(s.specs, name)
	}
}

func (s *Scheduler) Start() { s.cron.Start() }

// Stop 停止调度并等待正在执行的任务跑完（最多 30 秒）。
//
// robfig 的 Stop() 只是不再触发新一轮，**立即返回**——正在跑的任务还在后台。
// 不等就直接往下走的话，关停流程会在出账、扣费、续费跑到一半时
// 把数据库连接池关掉：任务拿到的是"连接已关闭"，事务不完整地中断，
// 而日志上看起来只是一次普通的关机。
//
// 30 秒是上限不是等待时长：任务提前结束就立刻返回。超时只打日志、照常返回——
// 卡住的任务不该把整个进程的关停也一起卡死（外面还有 SIGKILL 在等）。
func (s *Scheduler) Stop() {
	ctx := s.cron.Stop()
	select {
	case <-ctx.Done():
	case <-time.After(30 * time.Second):
		hlog.Warnf("定时任务未在 30 秒内结束，放弃等待继续关停")
	}
}
func (s *Scheduler) ListJobs() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := make([]string, 0, len(s.jobs))
	for name := range s.jobs {
		names = append(names, name)
	}
	return names
}

// JobInfo 一个已注册任务的调度信息。
type JobInfo struct {
	Name string    `json:"name"`
	Spec string    `json:"spec"`
	Next time.Time `json:"next"` // 下次执行时间；调度器未启动时为零值
	Prev time.Time `json:"prev"` // 上次调度触发时间（不代表执行成功）
}

// Jobs 返回全部已注册任务的调度信息。
//
// 后台的「定时任务」页要回答的第一个问题是「它到底在不在跑」——
// 只列任务名回答不了，得把 cron 表达式和下次执行时间一起给出去。
func (s *Scheduler) Jobs() []JobInfo {
	s.mu.RLock()
	specs := make(map[cron.EntryID]string, len(s.jobs))
	names := make(map[cron.EntryID]string, len(s.jobs))
	for name, id := range s.jobs {
		names[id] = name
		specs[id] = s.specs[name]
	}
	s.mu.RUnlock()

	out := make([]JobInfo, 0, len(names))
	for _, e := range s.cron.Entries() {
		name, ok := names[e.ID]
		if !ok {
			continue
		}
		out = append(out, JobInfo{Name: name, Spec: specs[e.ID], Next: e.Next, Prev: e.Prev})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
