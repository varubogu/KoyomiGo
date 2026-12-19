package main

import (
	"encoding/json"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"unsafe"
)

var file string

func crypt(b []byte, lock bool) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(b)), Data: unsafe.SliceData(b)}
	var out windows.DataBlob
	var err error
	if lock {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, 1, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, 1, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
func load(s *State) error {
	dir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	file = filepath.Join(dir, "Koyomi", "calendar.dat")
	b, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	b, err = crypt(b, false)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, s); err != nil {
		return err
	}
	for _, list := range [][]Event{s.Local, s.Google} {
		for i, e := range list {
			if e.All {
				list[i].Start = midnight(e.Start)
				list[i].End = midnight(e.End)
			}
		}
	}
	return nil
}
func save(s State) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	b, err = crypt(b, true)
	if err != nil {
		return err
	}
	dir := filepath.Dir(file)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "save")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), file)
}
