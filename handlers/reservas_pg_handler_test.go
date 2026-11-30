package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"atrevida-agenda-api/services"

	"github.com/gin-gonic/gin"
)

// Las reservas ya agendadas para dias futuros de la semana tambien se devuelven.
func TestBuildReservaResumenSemanaResponseIncluyeLosSeisDias(t *testing.T) {
	resp := buildReservaResumenSemanaResponse(services.ResumenReservasSemana{
		TotalReservas: 21,
		Lunes:         1,
		Martes:        2,
		Miercoles:     3,
		Jueves:        4,
		Viernes:       5,
		Sabado:        6,
	})

	dias := map[string]*int{"lunes": resp.Lunes, "martes": resp.Martes, "miercoles": resp.Miercoles, "jueves": resp.Jueves, "viernes": resp.Viernes, "sabado": resp.Sabado}
	want := map[string]int{"lunes": 1, "martes": 2, "miercoles": 3, "jueves": 4, "viernes": 5, "sabado": 6}
	for dia, got := range dias {
		if got == nil || *got != want[dia] {
			t.Errorf("%s = %v, want %d", dia, got, want[dia])
		}
	}
	if resp.TotalReservas != 21 {
		t.Errorf("TotalReservas = %d, want 21", resp.TotalReservas)
	}
}

func TestBuildReservaResumenIngresosSemanaResponseDomingoIncluyeSabado(t *testing.T) {
	fechaDomingo := time.Date(2026, time.May, 24, 0, 0, 0, 0, time.UTC)
	resp := buildReservaResumenIngresosSemanaResponse(fechaDomingo, services.ResumenIngresosSemana{
		TotalIngresos: 2100,
		Lunes:         100,
		Martes:        200,
		Miercoles:     300,
		Jueves:        400,
		Viernes:       500,
		Sabado:        600,
	})

	if resp.Sabado == nil || *resp.Sabado != 600 {
		t.Fatalf("Sabado = %v, want 600", resp.Sabado)
	}
}

func TestQueryLocalNombreDecodificaEspacios(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name     string
		rawQuery string
		want     string
	}{
		{
			name:     "espacio codificado como percent encoding",
			rawQuery: "local=SAN%20MARTIN",
			want:     "SAN MARTIN",
		},
		{
			name:     "espacio codificado como plus",
			rawQuery: "local=SAN+MARTIN",
			want:     "SAN MARTIN",
		},
		{
			name:     "sin local",
			rawQuery: "fecha=2026-07-02",
			want:     "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/bd/reservas/resumen?"+tc.rawQuery, nil)

			if got := queryLocalNombre(c); got != tc.want {
				t.Fatalf("queryLocalNombre() = %q, want %q", got, tc.want)
			}
		})
	}
}
