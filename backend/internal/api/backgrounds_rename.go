package api

import (
	"github.com/weaversgrainthorpe/HOPS/internal/assets"
)

// The built-in background category uploads go into, written once in assets.UploadsBackgroundCategory (the
// store's catalogue reads it too). 3.2 named it "Uploads", as on Settings › Icons (it was "Uploaded"); its id
// stays "uploaded".
var (
	uploadedBackgroundCategoryID   = assets.UploadsBackgroundCategory.ID
	UploadedBackgroundCategoryName = assets.UploadsBackgroundCategory.Name
)

const uploadedBackgroundCategoryOld = "Uploaded"

// (The old code's start-up rename of "Uploaded" to "Uploads" in backgrounds.json, and its two notices, went in
// phase 3.12 b5a: the upgrade names the category "Uploads" in the tables, store TestDataFolderUploadedCategoryIsUploadsWithNoRename.)
