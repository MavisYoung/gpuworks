package computecontainer

import (
	"gpuworks.ai/gpuworks/internal/accelerator"
	"gpuworks.ai/gpuworks/internal/server/api/dto"
)

// officialRepository holds the images of build/compute-container-images. A
// published tag never changes; a new build gets the next -rN.
const officialRepository = "gpuworks/gpuworks-compute-container"

// officialImages are what the create form suggests first. Nothing else about
// them is special: a container of one is a container of any image.
var officialImages = []dto.ComputeContainerOfferImage{
	{ID: "torch", Image: officialRepository + ":torch2.13.0-cuda12.9-r1", WebPort: 8888, Vendor: accelerator.VendorNVIDIA},
	{ID: "code", Image: officialRepository + ":code4.146.0-r1", WebPort: 8080},
	{ID: "ssh", Image: officialRepository + ":ssh-r1"},
}
