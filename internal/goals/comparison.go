package goals

import "time"

// Comparison is a user-pinned set of public quotes. Amounts are hundredths
// in the quoted currency. No exchange rate or shipping assumption is made.
type Comparison struct {
	Variant  string   `json:"variant"`
	Currency string   `json:"currency"`
	Ceiling  int64    `json:"ceiling"`
	URLs     []string `json:"urls"`
	Exclude  []string `json:"exclude,omitempty"`
	Until    string   `json:"until,omitempty"`
	Once     bool     `json:"once,omitempty"`
	Earliest string   `json:"earliest,omitempty"`
	Latest   string   `json:"latest,omitempty"`
	Decision string   `json:"decision,omitempty"` // local shortcut only
}
type Offer struct {
	URL        string    `json:"url"`
	Seller     string    `json:"seller"`
	Variant    string    `json:"variant"`
	Currency   string    `json:"currency"`
	Price      int64     `json:"price"`
	Extras     int64     `json:"extras"`
	Stock      string    `json:"stock"`
	Checked    time.Time `json:"checked"`
	Error      string    `json:"error,omitempty"`
	Assessment string    `json:"assessment"`
	Depart     string    `json:"depart,omitempty"`
	Arrive     string    `json:"arrive,omitempty"`
	Baggage    string    `json:"baggage,omitempty"`
	CancelBy   string    `json:"cancel_by,omitempty"`
}

func (o Offer) Total() int64 {
	if o.Price < 0 || o.Extras < 0 {
		return -1
	}
	return o.Price + o.Extras
}

type Inquiry struct {
	ID        string    `json:"id"`
	Connector string    `json:"connector"`
	Revision  string    `json:"revision"`
	Input     string    `json:"input"`
	Status    string    `json:"status"`
	Reference string    `json:"reference,omitempty"`
	At        time.Time `json:"at"`
	Problem   string    `json:"problem,omitempty"`
}
