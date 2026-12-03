package main

import (
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"unsafe"
)

// NTFS permissions must be applied when the directory is created. chmod(0700)
// alone does not remove the Windows ACL inherited from a shared drive.
func secureStateDir(path string) error {
	user, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return e
	}
	sid := user.User.Sid.String()
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	sd, e := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;" + sid + ")(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if e != nil {
		return e
	}
	name, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return e
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	e = windows.CreateDirectory(name, &sa)
	if e == nil {
		return nil
	}
	if !errors.Is(e, windows.ERROR_ALREADY_EXISTS) {
		return e
	}
	existing, e := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if e != nil {
		return e
	}
	acl, _, e := existing.DACL()
	if e != nil {
		return e
	}
	if acl == nil {
		return errors.New("state directory requires a private NTFS ACL")
	}
	for i := uint16(0); i < acl.AceCount; i++ {
		var a *windows.ACCESS_ALLOWED_ACE
		if e = windows.GetAce(acl, uint32(i), &a); e != nil {
			return e
		}
		if a.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if a.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE {
			who := (*windows.SID)(unsafe.Pointer(&a.SidStart)).String()
			if who == sid || who == "S-1-5-18" || who == "S-1-5-32-544" || who == "S-1-3-0" {
				continue
			}
		}
		return fmt.Errorf("existing state directory has a shared ACL; select a new dedicated NOCLIP_HOME")
	}
	return nil
}
