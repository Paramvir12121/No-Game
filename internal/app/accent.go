package app

import (
	"errors"
	"fmt"

	"nogame/internal/colors"
	"nogame/internal/model"
)

// SetAccent makes code (#rrggbb or #rgb) the UI's accent colour.
func (s *Service) SetAccent(code string) error {
	c, ok := colors.Normalize(code)
	if !ok {
		return fmt.Errorf("%q isn't a colour code: write it like #7653bf", code)
	}
	s.bgMu.Lock()
	defer s.bgMu.Unlock()
	st := s.Settings()
	if st.AccentColor == c {
		return nil
	}
	st.AccentColor = c
	return s.SaveSettings(st, "")
}

// ErrNoColour: the background has next to no colour to match.
var ErrNoColour = errors.New("the background is black, white and grey: there's no colour to match")

// BackgroundAccent is an accent colour matching the background: the main
// colour of the image (or of the video's still) shown, made fit for
// buttons. The built-in gradient's is the default violet.
func (s *Service) BackgroundAccent() (string, error) {
	st := s.Settings()
	pic := st.BackgroundImage
	if v, ok := s.VideoShown(); ok {
		pic = VideoPoster(v)
	}
	if pic == "" {
		return model.DefaultAccent, nil
	}
	img, err := decodeImage(pic)
	if err != nil {
		return "", err
	}
	c, ok := colors.Dominant(img)
	if !ok {
		return "", ErrNoColour
	}
	return colors.Hex(colors.Accent(c)), nil
}
