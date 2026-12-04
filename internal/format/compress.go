package format

import (
	"bufio"
	"compress/bzip2"
	"compress/gzip"
	"fmt"
	"io"
	"strings"

	dsbzip2 "github.com/dsnet/compress/bzip2"
	"github.com/klauspost/compress/zstd"
	"github.com/ulikunitz/xz"
)

// compressor writes a compressed stream.
type compressor interface {
	io.WriteCloser
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }

// normalizeCompression maps format-specific names to the internal names used
// by compressionWriter and compressionReader.
func normalizeCompression(name string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "gz", "gzip":
		return "gzip"
	case "bz2", "bzip2":
		return "bzip2"
	case "xz", "xzmt":
		return "xz"
	case "zst", "zstd":
		return "zstd"
	case "none", "uncompressed":
		return "none"
	default:
		return strings.ToLower(strings.TrimSpace(name))
	}
}

func compressionExtension(name string) string {
	switch normalizeCompression(name) {
	case "gzip":
		return ".gz"
	case "bzip2":
		return ".bz2"
	case "xz":
		return ".xz"
	case "zstd":
		return ".zst"
	default:
		return ""
	}
}

// compressionWriter wraps w with the requested compressor. A negative level
// selects the compressor's default.
func compressionWriter(name string, level int, w io.Writer) (compressor, error) {
	switch normalizeCompression(name) {
	case "none":
		return nopWriteCloser{Writer: w}, nil
	case "gzip":
		if level < 0 {
			return gzip.NewWriterLevel(w, gzip.DefaultCompression)
		}
		if level > 9 {
			level = 9
		}
		return gzip.NewWriterLevel(w, level)
	case "bzip2":
		conf := &dsbzip2.WriterConfig{}
		if level >= 1 && level <= 9 {
			conf.Level = level
		}
		return dsbzip2.NewWriter(w, conf)
	case "xz":
		return xz.NewWriter(w)
	case "zstd":
		opts := []zstd.EOption{}
		if level >= -5 && level <= 22 {
			opts = append(opts, zstd.WithEncoderLevel(zstd.EncoderLevelFromZstd(level)))
		}
		return zstd.NewWriter(w, opts...)
	default:
		return nil, fmt.Errorf("unknown compression type %q", name)
	}
}

// compressionReader returns a reader for a compressed stream. The caller must
// close the returned reader when it implements io.Closer.
func compressionReader(name string, r io.Reader) (io.Reader, error) {
	switch normalizeCompression(name) {
	case "none":
		return r, nil
	case "gzip":
		return gzip.NewReader(r)
	case "bzip2":
		return bzip2.NewReader(r), nil
	case "xz":
		return xz.NewReader(r)
	case "zstd":
		decoder, err := zstd.NewReader(r)
		if err != nil {
			return nil, err
		}
		return decoder.IOReadCloser(), nil
	default:
		return nil, fmt.Errorf("unknown compression type %q", name)
	}
}

// compressionFromPath returns the compression implied by a tar-like filename.
func compressionFromPath(path string) string {
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return "gzip"
	case strings.HasSuffix(lower, ".tar.bz2"), strings.HasSuffix(lower, ".tbz2"), strings.HasSuffix(lower, ".tbz"):
		return "bzip2"
	case strings.HasSuffix(lower, ".tar.xz"), strings.HasSuffix(lower, ".txz"):
		return "xz"
	case strings.HasSuffix(lower, ".tar.zst"), strings.HasSuffix(lower, ".tzst"):
		return "zstd"
	default:
		return "none"
	}
}

// tarExtension returns the compressed tar suffix for a compression type.
func tarExtension(name string) string {
	return ".tar" + compressionExtension(name)
}

// compressionLevel resolves a level option, using def when the user did not
// provide one.
func compressionLevel(level int, provided bool, def int) int {
	if !provided {
		return def
	}
	return level
}

// sniffCompression detects gzip, bzip2, xz, and zstd streams by magic bytes.
// It returns the compression name and a reader that still includes the peeked
// bytes.
func sniffCompression(r io.Reader) (string, io.Reader) {
	br := bufio.NewReader(r)
	head, _ := br.Peek(6)

	switch {
	case len(head) >= 2 && head[0] == 0x1f && head[1] == 0x8b:
		return "gzip", br
	case len(head) >= 3 && head[0] == 'B' && head[1] == 'Z' && head[2] == 'h':
		return "bzip2", br
	case len(head) >= 6 && string(head[:6]) == "\xfd7zXZ\x00":
		return "xz", br
	case len(head) >= 4 && head[0] == 0x28 && head[1] == 0xb5 && head[2] == 0x2f && head[3] == 0xfd:
		return "zstd", br
	default:
		return "none", br
	}
}
