package main

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"strconv"
)

type fakeStore struct {
	claimed map[string]bool
	status  map[string]string
	reason  map[string]string
	ids     int
}

func newFakeStore() *fakeStore {
	return &fakeStore{claimed: map[string]bool{}, status: map[string]string{}, reason: map[string]string{}}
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
	s.status[r.TaskID] = statusQueued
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
