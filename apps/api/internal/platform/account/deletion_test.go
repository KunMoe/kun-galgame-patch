package account

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"kun-galgame-patch-api/pkg/userclient"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeFeed struct {
	pages map[string]userclient.DeletedPage
	asked []string
}

func (f *fakeFeed) DeletedUsers(_ context.Context, cursor string, _ int) (userclient.DeletedPage, error) {
	f.asked = append(f.asked, cursor)
	if p, ok := f.pages[cursor]; ok {
		return p, nil
	}
	return userclient.DeletedPage{Users: []userclient.DeletedUser{}, NextCursor: cursor}, nil
}

type fakePurger struct {
	failOn int
	done   []int
}

func (p *fakePurger) PurgeDeletedAccount(_ context.Context, id int) error {
	if id == p.failOn {
		return errors.New("boom")
	}
	p.done = append(p.done, id)
	return nil
}

type memCursor struct{ saved []string }

func (m *memCursor) Load(context.Context) (string, error) {
	if len(m.saved) == 0 {
		return "", nil
	}
	return m.saved[len(m.saved)-1], nil
}

func (m *memCursor) Save(_ context.Context, c string) error {
	m.saved = append(m.saved, c)
	return nil
}

func fullPage(from int, next string) userclient.DeletedPage {
	users := make([]userclient.DeletedUser, deletionPage)
	for i := range users {
		users[i] = userclient.DeletedUser{ID: from + i}
	}
	return userclient.DeletedPage{Users: users, NextCursor: next}
}

func TestDeletionSyncDrainsAndPersistsCursor(t *testing.T) {
	feed := &fakeFeed{pages: map[string]userclient.DeletedPage{
		"":   fullPage(1, "c1"),
		"c1": {Users: []userclient.DeletedUser{{ID: 500}, {ID: 0}}, NextCursor: "c2"},
	}}
	purger, cursors := &fakePurger{}, &memCursor{}
	s := &DeletionSync{feed: feed, purger: purger, cursors: cursors}

	n, err := s.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, deletionPage+1, n)
	assert.Equal(t, []string{"c1", "c2"}, cursors.saved)
	assert.Equal(t, []string{"", "c1"}, feed.asked)

	n, err = s.Sync(context.Background())
	require.NoError(t, err)
	assert.Zero(t, n)
	assert.Equal(t, []string{"c1", "c2"}, cursors.saved, "an empty tail page saves nothing")
}

func TestDeletionSyncRetriesTheFailedPage(t *testing.T) {
	feed := &fakeFeed{pages: map[string]userclient.DeletedPage{
		"":   fullPage(1, "c1"),
		"c1": {Users: []userclient.DeletedUser{{ID: 700}, {ID: 701}}, NextCursor: "c2"},
	}}
	purger, cursors := &fakePurger{failOn: 700}, &memCursor{}
	s := &DeletionSync{feed: feed, purger: purger, cursors: cursors}

	_, err := s.Sync(context.Background())
	require.ErrorContains(t, err, strconv.Itoa(700))
	assert.Equal(t, []string{"c1"}, cursors.saved)
	assert.NotContains(t, purger.done, 701)

	purger.failOn = 0
	_, err = s.Sync(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"c1", "c2"}, cursors.saved)
	assert.Contains(t, purger.done, 701)
}
