package ha

// hint refines the generic mapping of a datapoint.
type hint struct {
	class    string // Home Assistant device class
	unit     string // overrides the unit reported by the CCU
	main     bool   // main function of its channel
	total    bool   // ever increasing counter
	disabled bool   // hidden until enabled in Home Assistant
	control  bool   // safe to offer as an enabled control
}

var hints = map[string]hint{
	"STATE":                     {class: "opening", main: true},
	"MOTION":                    {class: "motion", main: true},
	"PRESENCE_DETECTION_STATE":  {class: "occupancy", main: true},
	"PRESENCE_DETECTION_ACTIVE": {},
	"LOWBAT":                    {class: "battery"},
	"LOW_BAT":                   {class: "battery"},
	"SABOTAGE":                  {class: "tamper"},
	"RAINING":                   {class: "moisture"},
	"CONFIG_PENDING":            {disabled: true},
	"UPDATE_PENDING":            {disabled: true},
	"DUTYCYCLE":                 {class: "problem", disabled: true},
	"DUTY_CYCLE":                {class: "problem", disabled: true},
	"ERROR_CODE":                {disabled: true},
	"SELF_CALIBRATION_RESULT":   {disabled: true},
	"TEMPERATURE_OUT_OF_RANGE":  {class: "problem"},

	"TEMPERATURE":           {class: "temperature"},
	"ACTUAL_TEMPERATURE":    {class: "temperature"},
	"SET_POINT_TEMPERATURE": {class: "temperature", control: true},
	"SET_TEMPERATURE":       {class: "temperature", control: true},
	"HUMIDITY":              {class: "humidity", unit: "%"},
	"ILLUMINATION":          {class: "illuminance", unit: "lx"},
	"CURRENT_ILLUMINATION":  {class: "illuminance", unit: "lx", disabled: true},
	"WIND_SPEED":            {class: "wind_speed", unit: "km/h"},
	"RAIN_COUNTER":          {class: "precipitation", unit: "mm", total: true},
	"SUNSHINEDURATION":      {class: "duration", unit: "min", total: true},
	"OPERATING_VOLTAGE":     {class: "voltage", unit: "V"},
	"RSSI_DEVICE":           {class: "signal_strength", unit: "dBm", disabled: true},
	"POWER":                 {class: "power", unit: "W"},
	"VOLTAGE":               {class: "voltage", unit: "V"},
	"CURRENT":               {class: "current", unit: "mA"},
	"FREQUENCY":             {class: "frequency", unit: "Hz"},
	"ENERGY_COUNTER":        {class: "energy", unit: "Wh", total: true},
	"AIR_PRESSURE":          {class: "atmospheric_pressure", unit: "hPa"},
}

var labels = map[string]string{
	"TEMPERATURE": "Temperatur", "ACTUAL_TEMPERATURE": "Temperatur", "SET_POINT_TEMPERATURE": "Solltemperatur",
	"SET_TEMPERATURE": "Solltemperatur", "HUMIDITY": "Luftfeuchtigkeit", "ILLUMINATION": "Helligkeit",
	"CURRENT_ILLUMINATION": "Aktuelle Helligkeit", "BRIGHTNESS": "Helligkeit", "WIND_SPEED": "Windgeschwindigkeit",
	"RAINING": "Regen", "RAIN_COUNTER": "Regenmenge", "SUNSHINEDURATION": "Sonnenscheindauer",
	"LOWBAT": "Batterie", "LOW_BAT": "Batterie", "SABOTAGE": "Sabotage", "OPERATING_VOLTAGE": "Betriebsspannung",
	"RSSI_DEVICE": "Signalstärke", "CONFIG_PENDING": "Konfiguration ausstehend", "UPDATE_PENDING": "Update ausstehend",
	"DUTYCYCLE": "Duty Cycle", "DUTY_CYCLE": "Duty Cycle", "POWER": "Leistung", "VOLTAGE": "Spannung",
	"CURRENT": "Strom", "FREQUENCY": "Frequenz", "ENERGY_COUNTER": "Energie", "ERROR": "Fehler",
	"ERROR_OVERHEAT": "Überhitzung", "ERROR_OVERLOAD": "Überlast", "ERROR_REDUCED": "Leistung reduziert",
	"ERROR_UPDATE": "Update-Fehler", "ERROR_WIND_COMMUNICATION": "Windsensor Kommunikation", "ERROR_WIND_NORTH": "Windsensor Nordausrichtung",
	"TEMPERATURE_OUT_OF_RANGE":  "Temperatur außerhalb Bereich",
	"PRESENCE_DETECTION_ACTIVE": "Präsenzerkennung aktiv",
}
