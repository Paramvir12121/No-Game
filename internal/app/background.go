package app

import (
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/image/draw"

	"nogame/internal/model"
	"nogame/internal/video"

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
	s.bgMu.Lock()
	err = s.showImage(dst)
	s.bgMu.Unlock()
	if err != nil {
		os.Remove(dst)
		return err
	}
	s.log.Info("background set", "from", src, "to", dst)
	return nil
}

// ApplyRecentBackground shows an image used before again.
func (s *Service) ApplyRecentBackground(path string) error {
	s.bgMu.Lock()
	defer s.bgMu.Unlock()
	if !slices.Contains(s.Settings().RecentBackgrounds, path) {
		return fmt.Errorf("that image isn't among the recent ones")
	}
	if _, err := os.Stat(path); err != nil {
		s.forgetRecent(path)
		return fmt.Errorf("that image is gone")
	}
	return s.showImage(path)
}

// showImage makes path, one of our copies, the background image shown, and
// the newest of the recent images. One pushed off the end of those is
// deleted, as is the image shown until now if it isn't among them (it was
// forgotten). The caller holds bgMu.
func (s *Service) showImage(path string) error {
	st := s.Settings()
	old := st.BackgroundImage
	recent := []string{path}
	for _, p := range st.RecentBackgrounds {
		if p != "" && !slices.Contains(recent, p) {
			recent = append(recent, p)
		}
	}
	// An older install had no recent images: the one shown until now
	// becomes the first to pick again.
	if len(st.RecentBackgrounds) == 0 && old != "" && old != path {
		recent = append(recent, old)
	}
	var dropped []string
	if len(recent) > model.MaxRecentBackgrounds {
		recent, dropped = recent[:model.MaxRecentBackgrounds], recent[model.MaxRecentBackgrounds:]
	}
	st.BackgroundImage, st.RecentBackgrounds, st.BackgroundShow = path, recent, model.BackgroundShowImage
	if err := s.SaveSettings(st, ""); err != nil {
		return err
	}
	if old != "" && old != path && !slices.Contains(recent, old) {
		dropped = append(dropped, old)
	}
	for _, p := range dropped {
		s.removeManagedBackground(p)
	}
	return nil
}

// ForgetRecentBackground takes an image off the recent ones and deletes
// our copy, unless it is the one shown (which stays until replaced).
func (s *Service) ForgetRecentBackground(path string) error {
	s.bgMu.Lock()
	defer s.bgMu.Unlock()
	return s.forgetRecent(path)
}

func (s *Service) forgetRecent(path string) error {
	st := s.Settings()
	i := slices.Index(st.RecentBackgrounds, path)
	if i < 0 {
		return nil
	}
	st.RecentBackgrounds = slices.Delete(slices.Clone(st.RecentBackgrounds), i, i+1)
	if err := s.SaveSettings(st, ""); err != nil {
		return err
	}
	if path != st.BackgroundImage {
		s.removeManagedBackground(path)
	}
	return nil
}

// ClearBackground goes back to the built-in gradient when the image shows
// (a video showing goes on). The image stays among the recent ones.
func (s *Service) ClearBackground() error {
	s.bgMu.Lock()
	defer s.bgMu.Unlock()
	st := s.Settings()
	old := st.BackgroundImage
	st.BackgroundImage = ""
	if err := s.SaveSettings(st, ""); err != nil {
		return err
	}
	if !slices.Contains(st.RecentBackgrounds, old) {
		s.removeManagedBackground(old)
	}
	return nil
}

// Background videos: the window shows frames of no more than this size
// (scaled up to fill it), and files over videoMaxBytes aren't taken.
const (
	VideoFrameW, VideoFrameH = 1280, 720
	videoMaxBytes            = 2 << 30
	VideoLargeBytes          = 500 << 20 // worth asking before copying
)

// VideoExts are the video types SetBackgroundVideo accepts.
var VideoExts = video.Exts

// VideoPoster is the still of a background video: its first frame, shown
// while the video doesn't play.
func VideoPoster(videoPath string) string {
	if videoPath == "" {
		return ""
	}
	return strings.TrimSuffix(videoPath, filepath.Ext(videoPath)) + ".jpg"
}

// SetBackgroundVideo copies a video into the data folder, with a still of
// its first frame, and shows it as the background. The video must be one
// this computer can play.
func (s *Service) SetBackgroundVideo(src string) error {
	if !video.IsVideo(src) {
		return fmt.Errorf("%s isn't a video this app plays. Pick an MP4, MOV, WMV, WebM or GIF file", filepath.Base(src))
	}
	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("opening the video: %w", err)
	}
	if info.Size() > videoMaxBytes {
		return fmt.Errorf("%s is %d GB: too big for a background (2 GB at most)", filepath.Base(src), info.Size()>>30)
	}
	poster, err := video.Poster(src, VideoFrameW, VideoFrameH)
	if err != nil {
		return fmt.Errorf("%s can't be played: %w", filepath.Base(src), err)
	}
	dir := filepath.Join(s.dataDir, "backgrounds")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(dir, fmt.Sprintf("video-%d%s", s.now().UnixNano(), strings.ToLower(filepath.Ext(src))))
	if err := copyFile(src, dst); err != nil {
		os.Remove(dst)
		return fmt.Errorf("copying the video: %w", err)
	}
	if err := writeJPEG(VideoPoster(dst), poster); err != nil {
		os.Remove(dst)
		os.Remove(VideoPoster(dst))
		return fmt.Errorf("saving the video's still: %w", err)
	}
	s.bgMu.Lock()
	defer s.bgMu.Unlock()
	if err := s.showVideo(dst); err != nil {
		os.Remove(dst)
		os.Remove(VideoPoster(dst))
		return err
	}
	s.log.Info("background video set", "from", src, "to", dst)
	return nil
}

// showVideo makes path, one of our copies, the background video shown,
// and the newest of the recent videos. One pushed off the end of those is
// deleted, with its still. The caller holds bgMu.
func (s *Service) showVideo(path string) error {
	st := s.Settings()
	recent := []string{path}
	for _, p := range append([]string{st.BackgroundVideo}, st.RecentVideos...) {
		if p != "" && !slices.Contains(recent, p) {
			recent = append(recent, p)
		}
	}
	var dropped []string
	if len(recent) > model.MaxRecentVideos {
		recent, dropped = recent[:model.MaxRecentVideos], recent[model.MaxRecentVideos:]
	}
	st.BackgroundVideo, st.RecentVideos, st.BackgroundShow = path, recent, model.BackgroundShowVideo
	if err := s.SaveSettings(st, ""); err != nil {
		return err
	}
	for _, p := range dropped {
		s.removeVideo(p)
	}
	return nil
}

// ApplyRecentVideo shows a video used before again.
func (s *Service) ApplyRecentVideo(path string) error {
	s.bgMu.Lock()
	defer s.bgMu.Unlock()
	if !slices.Contains(s.Settings().RecentVideos, path) {
		return fmt.Errorf("that video isn't among the recent ones")
	}
	if _, err := os.Stat(path); err != nil {
		s.forgetVideo(path)
		return fmt.Errorf("that video is gone")
	}
	return s.showVideo(path)
}

// ForgetRecentVideo takes a video off the recent ones and deletes our
// copy and its still. The one set stops being the background video: the
// image (or the gradient) shows again.
func (s *Service) ForgetRecentVideo(path string) error {
	s.bgMu.Lock()
	defer s.bgMu.Unlock()
	return s.forgetVideo(path)
}

func (s *Service) forgetVideo(path string) error {
	st := s.Settings()
	i := slices.Index(st.RecentVideos, path)
	if i < 0 {
		return nil
	}
	st.RecentVideos = slices.Delete(slices.Clone(st.RecentVideos), i, i+1)
	if st.BackgroundVideo == path {
		st.BackgroundVideo, st.BackgroundShow = "", model.BackgroundShowImage
	}
	if err := s.SaveSettings(st, ""); err != nil {
		return err
	}
	s.removeVideo(path)
	return nil
}

// RemoveBackgroundVideo stops showing a background video; the image (or
// the gradient) shows again. The video stays among the recent ones, to
// pick again.
func (s *Service) RemoveBackgroundVideo() error {
	s.bgMu.Lock()
	defer s.bgMu.Unlock()
	st := s.Settings()
	st.BackgroundVideo, st.BackgroundShow = "", model.BackgroundShowImage
	return s.SaveSettings(st, "")
}

// ShowBackground chooses what the background shows: model.BackgroundShowImage,
// or model.BackgroundShowVideo when there is a video.
func (s *Service) ShowBackground(kind string) error {
	s.bgMu.Lock()
	defer s.bgMu.Unlock()
	st := s.Settings()
	if kind == model.BackgroundShowVideo && st.BackgroundVideo == "" {
		return fmt.Errorf("choose a video first")
	}
	st.BackgroundShow = kind
	return s.SaveSettings(st, "")
}

// VideoShown is the background video when it is what the background shows.
func (s *Service) VideoShown() (string, bool) {
	st := s.Settings()
	if st.BackgroundShow != model.BackgroundShowVideo || st.BackgroundVideo == "" {
		return "", false
	}
	return st.BackgroundVideo, true
}

// OnBattery reports whether the computer runs on its battery.
func (s *Service) OnBattery() bool { return s.ctl.OnBattery() }

// ReduceMotion reports whether the system asks for fewer animations.
func (s *Service) ReduceMotion() bool { return s.ctl.ReduceMotion() }

// ScreenRoom is the room on the app's screen, in pixels (see
// platform.Controller); ok false where it isn't known.
func (s *Service) ScreenRoom() (w, h int, ok bool) { return s.ctl.ScreenRoom() }

// OtherFullScreen reports whether another app fills the screen (a game, a
// film).
func (s *Service) OtherFullScreen() bool { return s.ctl.FullScreen() }

func (s *Service) removeVideo(path string) {
	if path == "" {
		return
	}
	s.removeManagedBackground(path)
	s.removeManagedBackground(VideoPoster(path))
}

// backgroundFiles are the files of the backgrounds folder that settings
// refer to: the image, the recent ones, the videos and their stills.
func backgroundFiles(st model.Settings) []string {
	out := append([]string{st.BackgroundImage}, st.RecentBackgrounds...)
	for _, v := range append([]string{st.BackgroundVideo}, st.RecentVideos...) {
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v, VideoPoster(v))
		}
	}
	return slices.DeleteFunc(out, func(p string) bool { return p == "" })
}

// copyFile copies src to a new file dst.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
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
