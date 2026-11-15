package models

import (
	"log"
	"testing"
)

// TestMisc - saving a group inserts it and gives it an id. The database comes
// from TestMain.
func TestMisc(t *testing.T) {
	g := &Group{Name: "newgroup", Description: "created by TestMisc"}
	g.Save()
	if g.ID == 0 {
		t.Fatalf("group was not saved")
	}
	if GetGroup("newgroup") == nil {
		t.Fatalf("GetGroup can not read back the group")
	}
	log.Println(g.Name, g.ID)
}
