package service

import (
	"testing"

	"kun-galgame-patch-api/internal/infrastructure/database/testdb"
	"kun-galgame-patch-api/internal/platform/chat/repository"
)

const roomOwner = 1499999941

func TestAGroupRoomIsCreatedAndJoinedByItsLink(t *testing.T) {
	db := testdb.Open(t)
	clean := func() {
		testdb.Exec(t, db, `DELETE FROM chat_room WHERE id IN (SELECT chat_room_id FROM chat_member WHERE user_id = $1)`, roomOwner)
		testdb.Exec(t, db, `DELETE FROM "user" WHERE id IN ($1, $2)`, roomOwner, roomOwner+1)
	}
	clean()
	t.Cleanup(clean)
	testdb.Exec(t, db, `INSERT INTO "user" (id, updated) VALUES ($1, now()), ($2, now())`, roomOwner, roomOwner+1)

	svc := New(repository.New(db), true)
	room, err := svc.CreateGroupRoom(t.Context(), roomOwner, "汉化组", "")
	if err != nil {
		t.Fatalf("CreateGroupRoom: %v", err)
	}
	if joined, err := svc.JoinRoomByLink(t.Context(), roomOwner+1, room.Link); err != nil || joined.ID != room.ID {
		t.Fatalf("JoinRoomByLink(%q) = %+v, %v", room.Link, joined, err)
	}
	if again, err := svc.CreateGroupRoom(t.Context(), roomOwner, "汉化组", ""); err != nil || again.Link == room.Link {
		t.Fatalf("a second room = %+v, %v", again, err)
	}
}
