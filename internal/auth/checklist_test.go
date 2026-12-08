package auth

import "testing"

func TestDefaultChecklistTemplatesMatchJavaSegmentCounts(t *testing.T) {
	tests := []struct {
		businessType string
		count        int
		firstTitle   string
	}{
		{"MERCADO", 5, "Elevar freezers e refrigeradores"},
		{"VAREJO", 5, "Elevar freezers e refrigeradores"},
		{"PADARIA", 4, "Elevar sacarias de farinha e insumos secos"},
		{"FARMACIA", 4, "Realocar medicamentos das gavetas e prateleiras baixas"},
		{"RESTAURANTE", 4, "Trancar câmaras frias e proteger motores de solo"},
		{"LANCHONETE", 4, "Trancar câmaras frias e proteger motores de solo"},
		{"ALIMENTACAO", 4, "Trancar câmaras frias e proteger motores de solo"},
		{"OFICINA", 3, "Elevar veículos e peças nos elevadores"},
		{"SALAO_BELEZA", 3, "Desconectar secadores, pranchas e autoclaves"},
		{"BELEZA", 3, "Desconectar secadores, pranchas e autoclaves"},
		{"OUTROS", 4, "Instalar barreiras de contenção nas entradas"},
		{"", 4, "Instalar barreiras de contenção nas entradas"},
	}
	for _, test := range tests {
		t.Run(test.businessType, func(t *testing.T) {
			items := DefaultChecklistTemplates(test.businessType)
			if len(items) != test.count {
				t.Fatalf("template count = %d, want %d", len(items), test.count)
			}
			if items[0].Title != test.firstTitle {
				t.Fatalf("first title = %q, want %q", items[0].Title, test.firstTitle)
			}
			for i, item := range items {
				if item.Order != i+1 || item.Title == "" || item.Description == "" {
					t.Fatalf("template %d has incomplete content/order: %#v", i, item)
				}
			}
		})
	}
}
