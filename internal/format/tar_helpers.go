package format

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"time"
)

func writeTarContents(root string, out io.Writer, mtime time.Time, owner *tarOwner) error {
	tw := tar.NewWriter(out)
	err := walkEntries(root, func(path string, _ os.DirEntry, info os.FileInfo) error {
		rel, err := relativeSlash(root, path)
		if err != nil {
			return err
		}
		name := rel
		if info.IsDir() {
			name += "/"
		}
		return writeTarEntry(tw, path, name, info, mtime, owner)
	})
	if err != nil {
		_ = tw.Close()
		return err
	}
	return tw.Close()
}

func writeTarEntry(tw *tar.Writer, path, name string, info os.FileInfo, mtime time.Time, owner *tarOwner) error {
	link := ""
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		link = target
	}
	header, err := tar.FileInfoHeader(info, link)
	if err != nil {
		return err
	}
	header.Name = name
	if owner != nil {
		header.Uid, header.Gid = owner.UID, owner.GID
		header.Uname, header.Gname = owner.UName, owner.GName
	}
	if !mtime.IsZero() {
		header.ModTime = mtime
	}
	header.AccessTime = time.Time{}
	header.ChangeTime = time.Time{}
	if err := tw.WriteHeader(header); err != nil {
		return err
	}
	if info.Mode().IsRegular() {
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		if _, err := io.Copy(tw, file); err != nil {
			_ = file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
	}
	return nil
}

func writeTarFile(tw *tar.Writer, name string, contents []byte, mode int64, mtime time.Time) error {
	header := &tar.Header{
		Name:     name,
		Mode:     mode,
		Size:     int64(len(contents)),
		ModTime:  mtime,
		Typeflag: tar.TypeReg,
		Uid:      0,
		Gid:      0,
		Uname:    "root",
		Gname:    "root",
		Format:   tar.FormatUSTAR,
	}
	if err := tw.WriteHeader(header); err != nil {
		return err
	}
	_, err := tw.Write(contents)
	return err
}

func tarContentsBytes(root string, mtime time.Time, owner *tarOwner) ([]byte, error) {
	var out bytes.Buffer
	if err := writeTarContents(root, &out, mtime, owner); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
