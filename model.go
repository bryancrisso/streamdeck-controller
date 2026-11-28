package streamdeck

const (
	// VendorElgato is Elgato Systems GmbH's USB vendor ID.
	VendorElgato uint16 = 0x0FD9
	// ProductMK2 is the USB product ID for the Stream Deck MK.2.
	ProductMK2 uint16 = 0x0080
)

// Model describes the hardware geometry and HID report framing for a Stream Deck variant.
type Model struct {
	Name             string
	VendorID         uint16
	ProductID        uint16
	Keys             int
	Cols             int
	Rows             int
	KeyWidth         int
	KeyHeight        int
	InputReportLen   int
	OutputReportLen  int
	FeatureReportLen int
	KeyStateOffset   int
	ImageHeaderLen   int
	Rotate180        bool
}

// ModelMK2 is the hardware specification for the Elgato Stream Deck MK.2.
var ModelMK2 = Model{
	Name:             "Stream Deck MK.2",
	VendorID:         VendorElgato,
	ProductID:        ProductMK2,
	Keys:             15,
	Cols:             5,
	Rows:             3,
	KeyWidth:         72,
	KeyHeight:        72,
	InputReportLen:   512,
	OutputReportLen:  1024,
	FeatureReportLen: 32,
	KeyStateOffset:   4,
	ImageHeaderLen:   8,
	Rotate180:        true,
}

var supportedModels = []Model{
	ModelMK2,
}

// LookupModel returns the matching Model definition for a USB vendor/product pair.
func LookupModel(vendorID, productID uint16) (Model, bool) {
	for _, m := range supportedModels {
		if m.VendorID == vendorID && m.ProductID == productID {
			return m, true
		}
	}
	return Model{}, false
}
