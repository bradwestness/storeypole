package main

//go:generate go tool storeypole generate inventory.go.v.md

// Inventory tracks physical stock and reservations for one bin.
type Inventory struct {
	Capacity int64 `json:"capacity"`
	OnHand   int64 `json:"on_hand"`
	Reserved int64 `json:"reserved"`
}

// Receive adds stock that fits within the bin's capacity.
func (bin *Inventory) Receive(quantity int64) bool {
	if quantity <= 0 || quantity > bin.Capacity-bin.OnHand {
		return false
	}
	bin.OnHand += quantity
	return true
}

// Reserve sets aside stock available for a future shipment.
func (bin *Inventory) Reserve(quantity int64) bool {
	if quantity <= 0 || quantity > bin.OnHand-bin.Reserved {
		return false
	}
	bin.Reserved += quantity
	return true
}

// Release makes reserved stock available again.
func (bin *Inventory) Release(quantity int64) bool {
	if quantity <= 0 || quantity > bin.Reserved {
		return false
	}
	bin.Reserved -= quantity
	return true
}

// Ship deducts reserved units from inventory.
func (bin *Inventory) Ship(quantity int64) bool {
	if quantity <= 0 || quantity > bin.Reserved {
		return false
	}
	bin.OnHand -= quantity
	bin.Reserved -= quantity
	return true
}
