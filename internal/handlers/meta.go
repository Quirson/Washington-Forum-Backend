package handlers

import "net/http"

type MetaHandler struct{}

func NewMetaHandler() *MetaHandler { return &MetaHandler{} }

func (h *MetaHandler) GetSALocations(w http.ResponseWriter, r *http.Request) {
	// Base: GTA SA Zones list (tu podes expandir com TODOS os bairros)
	locations := []string{
		"Los Santos", "San Fierro", "Las Venturas",
		"Red County", "Flint County", "Whetstone", "Tierra Robada", "Bone County",
		"Idlewood", "Ganton", "East Los Santos", "Jefferson", "Willowfield",
		"Vinewood", "Market", "Downtown Los Santos", "Verdant Bluffs", "Playa del Seville",
		"Montgomery", "Palomino Creek", "Blueberry", "Blueberry Acres", "Dillimore",
		"Angel Pine",
		"Hashbury", "Doherty", "Queens", "Garcia", "Ocean Flats",
		"Old Venturas Strip", "The Strip", "Redsands East", "Redsands West",
		"Fort Carson", "El Quebrados", "Bayside", "Aldea Malvada",
		"Verdant Meadows", "Lil' Probe Inn", "Las Payasadas", "El Castillo del Diablo",
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"locations": locations,
	})
}
