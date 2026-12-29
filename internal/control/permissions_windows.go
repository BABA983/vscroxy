package control

import (
	"errors"
	"os"
	"runtime"
	"unsafe"

	"github.com/baba983/vscroxy/internal/store"
	"golang.org/x/sys/windows"
)

func createPrivateTemp(dir string) (*os.File, error) {
	f, err := store.CreatePrivateTemp(dir, ".control-")
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	// Fail closed on filesystems that ignore or cannot represent the ACL.
	if err != nil || !privateFile(f, info) {
		f.Close()
		os.Remove(f.Name())
		return nil, errors.New("cannot verify private discovery protection")
	}
	return f, nil
}

func privateFile(f *os.File, _ os.FileInfo) bool {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	// Query the opened file, never its pathname: Load has already checked file
	// identity and must not validate an ACL belonging to a replacement path.
	sd, err := windows.GetSecurityInfo(windows.Handle(f.Fd()), windows.SE_FILE_OBJECT,
		windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	runtime.KeepAlive(f)
	return err == nil && privateWindowsDescriptor(sd, user.User.Sid)
}

func privateWindowsDescriptor(sd *windows.SECURITY_DESCRIPTOR, user *windows.SID) bool {
	if sd == nil || !sd.IsValid() {
		return false
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !owner.Equals(user) {
		return false
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		return false
	}
	dacl, defaulted, err := sd.DACL()
	// Accept only one explicit, non-inheritable allow ACE for the current user.
	// Unknown/object/callback ACEs, deny-based policies, NULL/empty DACLs and
	// extra principals fail closed rather than guessing at effective access.
	if err != nil || defaulted || dacl == nil || dacl.AceCount != 1 {
		return false
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil || ace == nil {
		return false
	}
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags != 0 || ace.Mask&windows.FILE_READ_DATA == 0 {
		return false
	}
	const sidOffset = unsafe.Offsetof(windows.ACCESS_ALLOWED_ACE{}.SidStart)
	if uintptr(ace.Header.AceSize) < sidOffset+8 {
		return false
	}
	sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
	return sid.IsValid() && uintptr(sid.Len()) <= uintptr(ace.Header.AceSize)-sidOffset && sid.Equals(user)
}
