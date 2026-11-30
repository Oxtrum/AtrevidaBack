package app

import (
	"context"
	"strings"
	"testing"

	"atrevida-agenda-api/services"
)

func TestEjecutarEventoJobDejaPasarLasPeticionesHTTP(t *testing.T) {
	for _, payload := range []string{
		`{"version":"2.0","routeKey":"GET /bd/reservas","body":"{\"job\":\"reportes\"}"}`,
		`{"resource":"/{proxy+}","httpMethod":"GET"}`,
		`no es json`,
	} {
		if _, esJob, err := EjecutarEventoJob(context.Background(), &Jobs{}, []byte(payload)); esJob || err != nil {
			t.Fatalf("%s: esJob=%v err=%v", payload, esJob, err)
		}
	}
}

func TestEjecutarEventoJobDeshabilitadoNoFallaParaQueNoSeReintente(t *testing.T) {
	envio := services.NewReportesEnvioService(nil, nil) // Habilitado=false
	res, esJob, err := EjecutarEventoJob(context.Background(), &Jobs{Reportes: envio}, []byte(`{"job":"reportes","programado":"2026-11-30T02:00:00Z"}`))
	if !esJob || err != nil {
		t.Fatalf("esJob=%v err=%v", esJob, err)
	}
	if r, ok := res.(ResultadoJob); !ok || !strings.Contains(r.Mensaje, "REPORTES_HABILITADO") {
		t.Fatalf("resultado = %#v", res)
	}
}

func TestEjecutarEventoJobDesconocido(t *testing.T) {
	if _, esJob, err := EjecutarEventoJob(context.Background(), &Jobs{}, []byte(`{"job":"otro"}`)); !esJob || err == nil {
		t.Fatalf("esJob=%v err=%v", esJob, err)
	}
}
