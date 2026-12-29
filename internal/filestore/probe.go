package filestore

import (
	"os"

	"github.com/google/uuid"
)

// Identity excludes credentials. Rotating a login must not move any files.
func Identity(b Backend) string {
	switch s := b.(type) {
	case Store:
		return Digest([]byte("directory\x00" + s.Root + "\x00" + s.Volume))
	case *webDAV:
		if s.client != nil {
			return Digest([]byte("dav\x00" + s.URL + "\x00" + s.Volume))
		}
	}
	return ""
}

// Probe checks the marker before touching the destination. Never create a
// marker or a missing mount. Only clean up the unique file created here.
func Probe(b Backend, writable bool) error {
	name := ".probe-" + uuid.NewString()
	data := []byte(uuid.NewString())
	switch s := b.(type) {
	case Store:
		r, err := s.root()
		if err != nil {
			return err
		}
		defer r.Close()
		if !writable {
			return nil
		}
		f, err := r.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return classify(err)
		}
		_, err = f.Write(data)
		if err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err == nil {
			err = closeErr
		}
		if err != nil {
			_ = r.Remove(name)
			return classify(err)
		}
		_, err = read(r, name, Digest(data))
		if e := r.Remove(name); e != nil {
			return classify(e)
		}
		return err
	case *webDAV:
		defer s.closeIdle()
		if err := s.check(Key{uuid.New(), uuid.New(), uuid.New()}); err != nil || !writable {
			return err
		}
		if _, _, err := s.request("PUT", name, data, ""); err != nil {
			return err
		}
		_, err := s.read(name, Digest(data))
		if _, _, e := s.request("DELETE", name, nil, ""); e != nil {
			return e
		}
		return err
	}
	return Offline
}
