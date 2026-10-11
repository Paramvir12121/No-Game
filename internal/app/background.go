package app

import (
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"

	// Formats a background can be picked in.
	_ "image/gif"
	_ "image/png"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

// BackgroundExts are the image types SetBackground accepts.
var BackgroundExts = []string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".tif", ".tiff"}

// Backgrounds larger than this are scaled down (keeping enough pixels to
// cover a 2560×1600 window) so the window doesn't hold a 50-megapixel photo.
const bgMaxW, bgMaxH = 2560, 1600

// IsBackgroundFile reports whether a file name has a supported image type.
func IsBackgroundFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	for _, e := range BackgroundExts {
		if e == ext {
			return true
		}
	}
	return false
}

// SetBackground decodes an image (PNG, JPEG, WebP, GIF, BMP or TIFF), saves a
// JPEG copy in the data folder, so it keeps working if the original moves
// and the window only ever loads a modest JPEG, and makes it the
// background.
func (s *Service) SetBackground(src string) error {
	if !IsBackgroundFile(src) {
		return fmt.Errorf("%s isn't a supported image. Pick a PNG, JPEG, WebP, GIF or BMP file", filepath.Base(src))
	}
	img, err := decodeImage(src)
	if err != nil {
		return err
	}
	dir := filepath.Join(s.dataDir, "backgrounds")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dir, fmt.Sprintf("background-%d.jpg", s.now().UnixNano()))
	if err := writeJPEG(dst, fitCover(img, bgMaxW, bgMaxH)); err != nil {
		os.Remove(dst)
		return fmt.Errorf("saving the background: %w", err)
	}
	st := s.Settings()
	old := st.BackgroundImage
	st.BackgroundImage = dst
	if err := s.SaveSettings(st, ""); err != nil {
		os.Remove(dst)
		return err
	}
	s.removeManagedBackground(old)
	s.log.Info("background set", "from", src, "to", dst)
	return nil
}

// ClearBackground goes back to the built-in gradient.
func (s *Service) ClearBackground() error {
	st := s.Settings()
	old := st.BackgroundImage
	st.BackgroundImage = ""
	if err := s.SaveSettings(st, ""); err != nil {
		return err
	}
	s.removeManagedBackground(old)
	return nil
}

// removeManagedBackground deletes a background file only if it is one of
// our copies inside the data folder.
func (s *Service) removeManagedBackground(path string) {
	if path == "" {
		return
	}
	dir := filepath.Join(s.dataDir, "backgrounds")
	if rel, err := filepath.Rel(dir, path); err == nil && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
		os.Remove(path)
	}
}

func decodeImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening the image: %w", err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if errors.Is(err, image.ErrFormat) {
		return nil, fmt.Errorf("%s isn't an image this app can read. Pick a PNG, JPEG, WebP, GIF or BMP file", filepath.Base(path))
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", filepath.Base(path), err)
	}
	return img, nil
}

// fitCover scales img down, keeping its aspect ratio, until one side
// matches the box: the result still covers a w×h area.
func fitCover(img image.Image, w, h int) image.Image {
	b := img.Bounds()
	scale := max(float64(w)/float64(b.Dx()), float64(h)/float64(b.Dy()))
	if scale >= 1 {
		return img
	}
	dst := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*scale+0.5)), max(1, int(float64(b.Dy())*scale+0.5))))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

// writeJPEG flattens transparency onto black (the window behind the image
// is dark anyway).
func writeJPEG(path string, img image.Image) error {
	b := img.Bounds()
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, b.Min, draw.Over)
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := jpeg.Encode(out, flat, &jpeg.Options{Quality: 90}); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
