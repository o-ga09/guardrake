package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"slices"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
)

type fakeStore struct {
	claimed  map[string]bool
	status   map[string]string
	reason   map[string]string
	records  map[string]taskRecord
	settings map[string][]byte
	audit    []auditEntry
	ids      int
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		claimed: map[string]bool{}, status: map[string]string{}, reason: map[string]string{},
		records: map[string]taskRecord{}, settings: map[string][]byte{},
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

type fakeQueue struct {
	bodies []string
	err    error
}

func (q *fakeQueue) Send(_ context.Context, body string) error {
	if q.err != nil {
		return q.err
	}
	q.bodies = append(q.bodies, body)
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
