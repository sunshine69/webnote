package models

import (
	"log"
	"os"
	"testing"
)

// seedUserForScan - a group plus a user in it: ScanAttachment owns every row it
// creates with the scanning user's id and first group.
func seedUserForScan(t *testing.T) *User {
	t.Helper()
	group := &Group{Name: "scan-test-group"}
	group.Save()
	if group.ID == 0 {
		t.Fatalf("group was not saved")
	}
	user := UserNew(User{
		Email:      "scan-test@example.com",
		FirstName:  "Scan",
		LastName:   "Tester",
		GroupNames: group.Name,
	})
	user = GetUser(user.Email)
	for _, g := range user.Groups {
		if g.ID == group.ID {
			return user
		}
	}
	t.Fatalf("user %s is not a member of group %s", user.Email, group.Name)
	return nil
}

func writeFileForScan(path string) error {
	return os.WriteFile(path, []byte("hello"), 0o644)
}

// TestAttachement - save then update an attachment. Runs against the throwaway
// database TestMain sets up.
func TestAttachement(t *testing.T) {
	a := &Attachment{Name: "test attachment 1", AttachedFile: "/tmp/t"}
	a.GroupID = 1
	a.AuthorID = 1
	a.Save()
	if a.ID == 0 {
		t.Fatalf("attachment was not saved")
	}

	a1 := GetAttachement("test attachment 1")
	if a1 == nil {
		t.Fatalf("GetAttachement could not find the attachment it just saved")
	}
	a1.AttachedFile = "/tmp/t1"
	a1.Save()

	a2 := GetAttachement("test attachment 1")
	if a2.AttachedFile != "/tmp/t1" {
		t.Fatalf("attachment file path did not stick, got %q", a2.AttachedFile)
	}
}

// TestScanAttachement - walk a directory and create attachment rows for the
// files found. Needs a user with a group, since the rows are owned by someone.
func TestScanAttachement(t *testing.T) {
	user := seedUserForScan(t)
	dir := t.TempDir()
	if e := writeFileForScan(dir + "/one.txt"); e != nil {
		t.Fatalf("write: %v", e)
	}

	found := ScanAttachment(dir, user)
	if len(found) != 1 {
		t.Fatalf("expected 1 attachment from scanning %s, got %d", dir, len(found))
	}
	if found[0].AuthorID != user.ID {
		t.Fatalf("attachment author = %d, want %d", found[0].AuthorID, user.ID)
	}
	log.Printf("scanned attachment: %s\n", found[0].Name)
}
