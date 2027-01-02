package syncer

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The key is sealed for this Windows account (DPAPI), as Voxel Study seals
// it (its src-tauri/src/phone/vault.rs): either app opens what the other did.

func init() { seal, unseal = dpapiSeal, dpapiOpen }

func dpapiSeal(b []byte) ([]byte, error) { return dpapi(b, true) }
func dpapiOpen(b []byte) ([]byte, error) { return dpapi(b, false) }

func dpapi(b []byte, sealing bool) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("nothing to seal or open")
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	var err error
	if sealing {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
