package models

import "time"

// BriefingSection represents a single parsed section from an NWS text product (AFD/HWO).
type BriefingSection struct {
	Name string `json:"name"`
	Body string `json:"body"`
}

// AFDReport holds a parsed NWS Area Forecast Discussion.
type AFDReport struct {
	ProductID     string            `json:"product_id"`
	WFO           string            `json:"wfo"`
	IssuingOffice string            `json:"issuing_office,omitempty"`
	IssuedAt      time.Time         `json:"issued_at"`
	KeyMessages   string            `json:"key_messages,omitempty"`
	Synopsis      string            `json:"synopsis,omitempty"`
	ShortTerm     string            `json:"short_term,omitempty"`
	LongTerm      string            `json:"long_term,omitempty"`
	Aviation      string            `json:"aviation,omitempty"`
	Spotter       string            `json:"spotter,omitempty"`
	Forecaster    string            `json:"forecaster,omitempty"`
	Sections      []BriefingSection `json:"sections,omitempty"`
	RawText       string            `json:"raw_text,omitempty"`
}

// HWOReport holds a parsed NWS Hazardous Weather Outlook.
type HWOReport struct {
	ProductID     string            `json:"product_id"`
	WFO           string            `json:"wfo"`
	IssuingOffice string            `json:"issuing_office,omitempty"`
	IssuedAt      time.Time         `json:"issued_at"`
	Day1          string            `json:"day1,omitempty"`
	Days2To7      string            `json:"days_2_to_7,omitempty"`
	Spotter       string            `json:"spotter,omitempty"`
	NoHazards     bool              `json:"no_hazards"`
	Sections      []BriefingSection `json:"sections,omitempty"`
	RawText       string            `json:"raw_text,omitempty"`
}

// BriefingPayload encapsulates WFO AFD and HWO products for a location.
type BriefingPayload struct {
	Location  string     `json:"location"`
	Latitude  float64    `json:"latitude"`
	Longitude float64    `json:"longitude"`
	WFO       string     `json:"wfo"`
	FetchedAt time.Time  `json:"fetched_at"`
	AFD       *AFDReport `json:"afd,omitempty"`
	HWO       *HWOReport `json:"hwo,omitempty"`
	Warnings  []string   `json:"warnings,omitempty"`
}
