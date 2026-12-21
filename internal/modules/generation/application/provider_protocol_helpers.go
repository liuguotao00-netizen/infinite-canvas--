package application

import (
	kernel "mfncanvas/internal/platform/kernel"

	generationsvc "mfncanvas/internal/modules/generation/service"

	channelsservice "mfncanvas/internal/modules/channels/service"
)

// protocolVideoOperation 只读 metadata。videoEditOperation 优先于 videoOperation。
func ProtocolVideoOperation(input channelsservice.Input) string {
	return kernel.FirstNonBlankRaw(generationsvc.MetadataString(input.Metadata, "videoEditOperation"), generationsvc.MetadataString(input.Metadata, "videoOperation"))
}

func VideoImageRoleOrDefault(input channelsservice.Input, image channelsservice.Media, fallback string) string {
	if image.Role == "first_frame" || image.Role == "last_frame" {
		return image.Role
	}
	if ProtocolVideoOperation(input) == "reference_to_video" {
		return "reference_image"
	}
	if id := generationsvc.MetadataString(input.Metadata, "videoStartFrameNodeId"); id != "" && image.ID == id {
		return "first_frame"
	}
	if id := generationsvc.MetadataString(input.Metadata, "videoEndFrameNodeId"); id != "" && image.ID == id {
		return "last_frame"
	}
	return fallback
}
