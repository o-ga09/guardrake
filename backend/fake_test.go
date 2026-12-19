package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
)

type fakeStore struct {
	mu       sync.Mutex
	claimed  map[string]bool
	status   map[string]string
	reason   map[string]string
	records  map[string]taskRecord
	settings map[string][]byte
	usage          map[string]dailyUsage
	usageErr       error
	egressRequests map[string]egressRequest
	triggerRuns    map[string]int
	audit          []auditEntry
	ids            int
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		claimed: map[string]bool{}, status: map[string]string{}, reason: map[string]string{},
		records: map[string]taskRecord{}, settings: map[string][]byte{}, usage: map[string]dailyUsage{},
		egressRequests: map[string]egressRequest{}, triggerRuns: map[string]int{},
	}
}

// add puts a task in the store as it is.
func (s *fakeStore) add(r taskRecord) {
	s.records[r.id()], s.status[r.id()] = r, r.Status
}

func (s *fakeStore) Update(_ context.Context, id string, from []string, set map[string]any) (bool, error) {
	if !slices.Contains(from, s.status[id]) {
		return false, nil
	}
	item, err := attributevalue.MarshalMap(s.records[id])
	if err != nil {
		return false, err
	}
	for name, value := range set {
		if value == nil {
			delete(item, name)
			continue
		}
		if item[name], err = attributevalue.Marshal(value); err != nil {
			return false, err
		}
	}
	var r taskRecord
	if err := attributevalue.UnmarshalMap(item, &r); err != nil {
		return false, err
	}
	r.PK, r.UpdatedAt = "task#"+id, testNow.Unix()
	if to, ok := set["status"].(string); ok {
		s.status[id] = to
	}
	if reason, ok := set["reason"].(string); ok {
		s.reason[id] = reason
	}
	r.Status = s.status[id]
	s.records[id] = r
	return true, nil
}

func (s *fakeStore) ClaimAutofix(_ context.Context, id, sha string, set map[string]any) (bool, error) {
	cur, ok := s.records[id]
	if !ok || cur.WaitKind != waitKindCI || cur.HeadSHA != sha || cur.LastAutofixSHA == sha {
		return false, nil
	}
	item, err := attributevalue.MarshalMap(cur)
	if err != nil {
		return false, err
	}
	for name, value := range set {
		if value == nil {
			delete(item, name)
			continue
		}
		if item[name], err = attributevalue.Marshal(value); err != nil {
			return false, err
		}
	}
	var r taskRecord
	if err := attributevalue.UnmarshalMap(item, &r); err != nil {
		return false, err
	}
	r.PK, r.UpdatedAt = "task#"+id, testNow.Unix()
	if to, ok := set["status"].(string); ok {
		s.status[id] = to
	}
	r.Status = s.status[id]
	s.records[id] = r
	return true, nil
}

func (s *fakeStore) Get(_ context.Context, id string) (taskRecord, bool, error) {
	r, ok := s.records[id]
	r.Status = s.status[id]
	return r, ok, nil
}

func (s *fakeStore) List(context.Context) ([]taskRecord, error) {
	var out []taskRecord
	for id, r := range s.records {
		r.Status = s.status[id]
		out = append(out, r)
	}
	return out, nil
}

func (s *fakeStore) Setting(_ context.Context, name string, out any) error {
	if data, ok := s.settings[name]; ok {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (s *fakeStore) PutSetting(_ context.Context, name string, value any) (err error) {
	s.settings[name], err = json.Marshal(value)
	return err
}

func (s *fakeStore) Audit(_ context.Context, e auditEntry) error {
	s.audit = append(s.audit, e)
	return nil
}

func (s *fakeStore) AuditLog(context.Context) ([]auditEntry, error) { return s.audit, nil }

func (s *fakeStore) DailyUsage(_ context.Context, date string) (dailyUsage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.usageErr != nil {
		return dailyUsage{}, s.usageErr
	}
	d := s.usage[date]
	d.PK = "usage#" + date
	return d, nil
}

func (s *fakeStore) AddDailyUsage(_ context.Context, date string, u taskUsage) (dailyUsage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.usageErr != nil {
		return dailyUsage{}, s.usageErr
	}
	d := s.usage[date]
	d.PK = "usage#" + date
	for _, c := range u.Models {
		d.InputTokens += c.InputTokens
		d.OutputTokens += c.OutputTokens
		d.CacheCreation += c.CacheCreationTokens
		d.CacheRead += c.CacheReadTokens
	}
	d.TotalTokens += u.TotalTokens
	d.CostMicrosUSD += u.CostMicrosUSD
	if u.TotalTokens > 0 && !u.CostKnown {
		d.CostUnknown++
	}
	s.usage[date] = d
	return d, nil
}

func (s *fakeStore) MarkDailyWarned(_ context.Context, date string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.usage[date]
	if d.Warned80 {
		return false, nil
	}
	d.PK = "usage#" + date
	d.Warned80 = true
	s.usage[date] = d
	return true, nil
}

func (s *fakeStore) RecordBlockedEgress(_ context.Context, host, taskID, repo string, count int, at time.Time) error {
	h := normalizeHost(host)
	if h == "" || !domainName.MatchString(h) {
		return nil
	}
	if count < 1 {
		count = 1
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	unix := at.Unix()
	cur, exists := s.egressRequests[h]
	if !exists {
		s.egressRequests[h] = egressRequest{
			PK:          "egress#" + h,
			Host:        h,
			Status:      egressStatusPending,
			FirstTaskID: taskID,
			FirstRepo:   repo,
			LastTaskID:  taskID,
			LastRepo:    repo,
			Count:       count,
			FirstSeenAt: unix,
			LastSeenAt:  unix,
		}
		return nil
	}
	if cur.Status != egressStatusDenied {
		cur.Status = egressStatusPending
	}
	cur.LastTaskID = taskID
	cur.LastRepo = repo
	cur.LastSeenAt = unix
	cur.Count += count
	s.egressRequests[h] = cur
	return nil
}

func (s *fakeStore) ListEgressRequests(context.Context) ([]egressRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]egressRequest, 0, len(s.egressRequests))
	for _, r := range s.egressRequests {
		out = append(out, r)
	}
	return out, nil
}

func (s *fakeStore) GetEgressRequest(_ context.Context, host string) (egressRequest, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.egressRequests[normalizeHost(host)]
	return r, ok, nil
}

func (s *fakeStore) PutEgressRequest(_ context.Context, req egressRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := normalizeHost(req.Host)
	req.PK = "egress#" + h
	req.Host = h
	s.egressRequests[h] = req
	return nil
}

func (s *fakeStore) AddTaskAllowedDomain(_ context.Context, taskID, host string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.records[taskID]
	if !ok {
		return false, nil
	}
	cur.AllowedDomains = appendUniqueDomain(cur.AllowedDomains, host)
	cur.UpdatedAt = testNow.Unix()
	s.records[taskID] = cur
	return true, nil
}

func (s *fakeStore) IncrementTriggerRun(_ context.Context, channel, date string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := channel + "#" + date
	s.triggerRuns[k]++
	return s.triggerRuns[k], nil
}

func (s *fakeStore) Claim(_ context.Context, delivery string) (bool, error) {
	if s.claimed[delivery] {
		return false, nil
	}
	s.claimed[delivery] = true
	return true, nil
}

func (s *fakeStore) Release(_ context.Context, delivery string) error {
	delete(s.claimed, delivery)
	return nil
}

func (s *fakeStore) NextID(context.Context) (string, error) {
	s.ids++
	return "task_" + strconv.Itoa(s.ids), nil
}

func (s *fakeStore) Create(_ context.Context, r Request) error {
	s.add(newTaskRecord(r, testNow))
	return nil
}

func (s *fakeStore) Transition(_ context.Context, id, from, to, reason string) (bool, error) {
	if s.status[id] != from {
		return false, nil
	}
	s.status[id], s.reason[id] = to, reason
	return true, nil
}

type startedFlow struct {
	Name  string
	Input flowInput
	Raw   string
}

type resumedFlow struct {
	Token  string
	Output string
}

type failedFlow struct {
	Token string
	Cause string
}

type fakeFlow struct {
	started   []startedFlow
	resumed   []resumedFlow
	failed    []failedFlow
	startErr  error
	resumeErr error
	failErr   error
}

func (f *fakeFlow) Start(_ context.Context, name string, input any) error {
	if f.startErr != nil {
		return f.startErr
	}
	data, err := json.Marshal(input)
	if err != nil {
		return err
	}
	var fi flowInput
	_ = json.Unmarshal(data, &fi)
	f.started = append(f.started, startedFlow{Name: name, Input: fi, Raw: string(data)})
	return nil
}

func (f *fakeFlow) Resume(_ context.Context, token string, output any) error {
	if f.resumeErr != nil {
		return f.resumeErr
	}
	data, err := json.Marshal(output)
	if err != nil {
		return err
	}
	f.resumed = append(f.resumed, resumedFlow{Token: token, Output: string(data)})
	return nil
}

func (f *fakeFlow) Fail(_ context.Context, token, cause string) error {
	if f.failErr != nil {
		return f.failErr
	}
	f.failed = append(f.failed, failedFlow{Token: token, Cause: cause})
	return nil
}

type fakeBlobs map[string][]byte

func (b fakeBlobs) Get(_ context.Context, key string) (io.ReadCloser, error) {
	data, ok := b[key]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (b fakeBlobs) Put(_ context.Context, key string, data []byte) error {
	b[key] = data
	return nil
}
