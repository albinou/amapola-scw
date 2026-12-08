package handler

import "testing"

func TestEventType(t *testing.T) {
	tests := []struct {
		name    string
		summary string
		want    string
	}{
		{"emerald distribution", "🍀 Distribution AMAPOLA", TypeDistribution},
		{"plain distribution", "Distribution AMAPOLA", TypeDistribution},
		{"double distribution", "⚠️ Double distribution AMAPOLA", TypeDistribution},
		{"festive distribution", "🍻 Distribution festive AMAPOLA", TypeDistribution},
		{"extra distribution", "Distribution exceptionnelle de pommes / poires", TypeDistribution},
		{"cancelled distribution", "⚠️ Pas de distribution AMAPOLA", TypeOther},
		{"cancelled distribution uppercase", "⚠️ PAS de distribution AMAPOLA", TypeOther},
		{"cancelled distribution attention", "ATTENTION ⚠️ - Pas de distribution AMAPOLA", TypeOther},

		{"apero", "Apéro AMAPOLA", TypeApero},
		{"apero with beer", "Apéro AMAPOLA 🍻", TypeApero},
		{"am-apero embeds apero", "Amapéro visio", TypeApero},
		{"pot", "🍻 Pot AMAPOLA", TypeApero},
		{"pot festif", "🥂 Pot festif AMAPOLA", TypeApero},

		{"visite", "🍎🍐 Visite du verger de Pauline et Rodolphe", TypeVisite},
		{"atelier", "🥗 Atelier au Village Potager", TypeAtelier},

		// "Potager" and "pote" must NOT match the whole-word "pot".
		{"potager not pot", "AMAPOLA - Journée au Village Potager", TypeOther},
		{"pote not pot", "AMAPOLA en fête - Amène ton pote !", TypeOther},

		{"other ag", "Assemblée générale AMAPOLA", TypeOther},
		{"other farm day all day", "AMAPOLA - Journée à la ferme", TypeOther},
		{"other empty", "", TypeOther},
		{"other whitespace", "   Stand AMAPOLA   ", TypeOther},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := eventType(tt.summary); got != tt.want {
				t.Errorf("eventType(%q) = %q, want %q", tt.summary, got, tt.want)
			}
		})
	}
}
