package computecontainer

import (
	"strings"

	"gpuworks.ai/gpuworks/internal/accelerator"
	"gpuworks.ai/gpuworks/internal/server/api/dto"
)

// officialRepository holds the images of build/compute-container-images. A
// published tag never changes; a new build gets the next -rN.
const officialRepository = "gpuworks/gpuworks-compute-container"

// officialCopies are the other repositories the same tags are published to,
// for nodes that reach Docker Hub slowly or not at all.
var officialCopies = []string{"swr.cn-southwest-2.myhuaweicloud.com/" + officialRepository}

// copiesOf are the other references of image when it is an official one.
func copiesOf(image string) []string {
	tag, official := strings.CutPrefix(image, officialRepository+":")
	if !official {
		return nil
	}
	out := make([]string, len(officialCopies))
	for i, repository := range officialCopies {
		out[i] = repository + ":" + tag
	}
	return out
}

// officialImages are what the create form suggests first. Nothing else about
// them is special: a container of one is a container of any image.
var officialImages = []dto.ComputeContainerOfferImage{
	{ID: "torch", Image: officialRepository + ":torch2.13.0-cuda12.9-r1", WebPort: 8888, Vendor: accelerator.VendorNVIDIA},
	{ID: "code", Image: officialRepository + ":code4.146.0-r1", WebPort: 8080},
	{ID: "desktop", Image: officialRepository + ":desktop-r1", WebPort: 6901},
	{ID: "ssh", Image: officialRepository + ":ssh-r1"},
}
