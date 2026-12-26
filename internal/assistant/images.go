package assistant

import (
	"errors"
	"fmt"

	"github.com/gjovanovicst/auth_api/internal/ai"
)

const (
	// MaxImagesPerMessage is the number of image attachments accepted per user message.
	MaxImagesPerMessage = 3
	// MaxImageBytes is the raw byte cap for one image.
	MaxImageBytes = 5 << 20
	// MaxTotalImageBytes is the raw byte cap for all images in one message.
	MaxTotalImageBytes = 10 << 20
)

func allowedImageMIME(mime string) bool {
	switch mime {
	case "image/png", "image/jpeg", "image/webp":
		return true
	}
	return false
}

// AllowedImageMIME reports whether the assistant accepts this sniffed image type.
func AllowedImageMIME(mime string) bool { return allowedImageMIME(mime) }

// ValidateImages enforces the assistant's image attachment limits and allowlist.
func ValidateImages(images []ai.ImageAttachment) error {
	if len(images) > MaxImagesPerMessage {
		return fmt.Errorf("too many images (max %d)", MaxImagesPerMessage)
	}
	total := 0
	for _, image := range images {
		if !allowedImageMIME(image.MIME) {
			return errors.New("only PNG, JPEG and WebP images are supported")
		}
		if len(image.Data) == 0 {
			return errors.New("image is empty")
		}
		if len(image.Data) > MaxImageBytes {
			return fmt.Errorf("image is too large (max %d MB)", MaxImageBytes>>20)
		}
		total += len(image.Data)
		if total > MaxTotalImageBytes {
			return fmt.Errorf("images are too large in total (max %d MB)", MaxTotalImageBytes>>20)
		}
	}
	return nil
}
