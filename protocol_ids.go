package relay

type protocolEntry struct {
	Min   int
	Value int
}

const (
	loginSuccessID         = 0x02
	loginCompressionID     = 0x03
	loginPluginRequestID   = 0x04
	loginPluginResponseID  = 0x02
	loginAckID             = 0x03
	loginDisconnectID      = 0x00
	configStartProtocol    = 764
	loginPluginMinProtocol = 393
	compressionMinProtocol = 47
)

var playLoginTable = []protocolEntry{
	{Min: 4, Value: 0x01},
	{Min: 47, Value: 0x01},
	{Min: 76, Value: 0x24},
	{Min: 107, Value: 0x23},
	{Min: 108, Value: 0x23},
	{Min: 210, Value: 0x23},
	{Min: 315, Value: 0x23},
	{Min: 316, Value: 0x23},
	{Min: 321, Value: 0x24},
	{Min: 335, Value: 0x23},
	{Min: 351, Value: 0x24},
	{Min: 393, Value: 0x25},
	{Min: 404, Value: 0x25},
	{Min: 477, Value: 0x25},
	{Min: 498, Value: 0x25},
	{Min: 573, Value: 0x26},
	{Min: 578, Value: 0x26},
	{Min: 734, Value: 0x25},
	{Min: 735, Value: 0x25},
	{Min: 751, Value: 0x24},
	{Min: 754, Value: 0x24},
	{Min: 755, Value: 0x26},
	{Min: 758, Value: 0x26},
	{Min: 759, Value: 0x23},
	{Min: 760, Value: 0x25},
	{Min: 761, Value: 0x24},
	{Min: 762, Value: 0x28},
	{Min: 763, Value: 0x28},
	{Min: 764, Value: 0x29},
	{Min: 765, Value: 0x29},
	{Min: 766, Value: 0x2b},
	{Min: 767, Value: 0x2b},
	{Min: 768, Value: 0x2c},
	{Min: 769, Value: 0x2c},
	{Min: 770, Value: 0x2b},
	{Min: 773, Value: 0x30},
	{Min: 775, Value: 0x31},
}

var playRespawnTable = []protocolEntry{
	{Min: 4, Value: 0x07},
	{Min: 47, Value: 0x07},
	{Min: 76, Value: 0x33},
	{Min: 107, Value: 0x33},
	{Min: 210, Value: 0x33},
	{Min: 315, Value: 0x33},
	{Min: 316, Value: 0x33},
	{Min: 321, Value: 0x35},
	{Min: 335, Value: 0x34},
	{Min: 338, Value: 0x35},
	{Min: 351, Value: 0x36},
	{Min: 393, Value: 0x38},
	{Min: 404, Value: 0x38},
	{Min: 477, Value: 0x3a},
	{Min: 498, Value: 0x3a},
	{Min: 573, Value: 0x3b},
	{Min: 578, Value: 0x3b},
	{Min: 734, Value: 0x3a},
	{Min: 735, Value: 0x3a},
	{Min: 751, Value: 0x39},
	{Min: 754, Value: 0x39},
	{Min: 755, Value: 0x3d},
	{Min: 758, Value: 0x3d},
	{Min: 759, Value: 0x3b},
	{Min: 760, Value: 0x3e},
	{Min: 761, Value: 0x3d},
	{Min: 762, Value: 0x41},
	{Min: 763, Value: 0x41},
	{Min: 764, Value: 0x43},
	{Min: 765, Value: 0x45},
	{Min: 766, Value: 0x47},
	{Min: 768, Value: 0x4c},
	{Min: 770, Value: 0x4b},
	{Min: 773, Value: 0x50},
	{Min: 775, Value: 0x52},
}

var playStartConfigurationTable = []protocolEntry{
	{Min: 764, Value: 0x65},
	{Min: 765, Value: 0x67},
	{Min: 766, Value: 0x69},
	{Min: 768, Value: 0x70},
	{Min: 770, Value: 0x6f},
	{Min: 773, Value: 0x74},
	{Min: 775, Value: 0x76},
}

var playConfigAckTable = []protocolEntry{
	{Min: 764, Value: 0x0b},
	{Min: 766, Value: 0x0c},
	{Min: 768, Value: 0x0e},
	{Min: 771, Value: 0x0f},
	{Min: 775, Value: 0x10},
}

var configFinishTable = []protocolEntry{
	{Min: 764, Value: 0x02},
	{Min: 766, Value: 0x03},
}

func lookupProtocolID(table []protocolEntry, protocol int) (int, bool) {
	value := 0
	found := false

	for _, entry := range table {
		if protocol < entry.Min {
			break
		}
		value = entry.Value
		found = true
	}

	return value, found
}

func playLoginID(protocol int) (int, bool) {
	return lookupProtocolID(playLoginTable, protocol)
}

func playRespawnID(protocol int) (int, bool) {
	return lookupProtocolID(playRespawnTable, protocol)
}

func playStartConfigurationID(protocol int) (int, bool) {
	return lookupProtocolID(playStartConfigurationTable, protocol)
}

func playConfigAckID(protocol int) (int, bool) {
	return lookupProtocolID(playConfigAckTable, protocol)
}

func configFinishID(protocol int) (int, bool) {
	return lookupProtocolID(configFinishTable, protocol)
}
