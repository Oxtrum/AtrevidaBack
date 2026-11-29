package pgsql

import (
	"strings"
	"testing"
	"time"
)

func TestServiciosPersonalSQLNumeraLosParametros(t *testing.T) {
	d := func(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }
	local := 2
	consulta, args := serviciosPersonalSQL(FiltroServiciosPersonal{
		Desde: d("2026-11-01"), Hasta: d("2026-11-30"), AntDesde: d("2026-10-01"), AntHasta: d("2026-10-31"),
		LocalID: &local, PersonaClave: "e4", ServicioClave: "s:masaje", Busqueda: "Masáje",
	})
	// antDesde, hasta, local, empleado, desde, servicio, busqueda
	if len(args) != 7 {
		t.Fatalf("args = %d (%v); se esperaban 7", len(args), args)
	}
	for _, frag := range []string{"a.fecha_atencion >= $1", "a.fecha_atencion <= $2", "a.local_id = $3", "a.empleado_id = $4",
		"fecha_atencion >= $5", "fecha_atencion < $5", "f.servicio_clave = $6", "LIKE $7", columnasSQL} {
		if !strings.Contains(consulta, frag) {
			t.Fatalf("falta %q en la consulta", frag)
		}
	}
	if args[4] != d("2026-11-01") || args[6] != "%masaje%" {
		t.Fatalf("args inesperados: %v", args)
	}
	if strings.Contains(conColumnas(consulta, "COUNT(*)"), columnasSQL) {
		t.Fatal("conColumnas debe reemplazar la marca")
	}
}

func TestAtencionesPersonaSQLFiltraPorNombreSinFicha(t *testing.T) {
	consulta, args := atencionesPersonaSQL(FiltroAtencionesPersona{PersonaClave: "nana perez", ServicioClave: "x"})
	if len(args) != 4 || args[2] != "nana perez" || args[3] != "x" {
		t.Fatalf("args inesperados: %v", args)
	}
	if !strings.Contains(consulta, "a.empleado_id IS NULL AND") || !strings.Contains(consulta, "b.servicio_clave = $4") {
		t.Fatalf("filtro de persona sin ficha ausente: %s", consulta)
	}
}

func TestValidarClaves(t *testing.T) {
	for clave, ok := range map[string]bool{"e4": true, "e": false, "eX": false, "e-3": false, "nmaria": true, "": false, "4": false} {
		if ValidarPersonaClave(clave) != ok {
			t.Errorf("ValidarPersonaClave(%q) != %v", clave, ok)
		}
	}
	for clave, ok := range map[string]bool{"x": true, "s:facial": true, "s:": false, "facial": false} {
		if ValidarServicioClave(clave) != ok {
			t.Errorf("ValidarServicioClave(%q) != %v", clave, ok)
		}
	}
}

func TestRankingServiciosSQLNumeraLosParametros(t *testing.T) {
	d := func(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }
	local := 1
	consulta, args := rankingServiciosSQL(FiltroRankingServicios{
		Desde: d("2026-11-01"), Hasta: d("2026-11-30"), AntDesde: d("2026-10-01"), AntHasta: d("2026-10-31"),
		LocalID: &local, PersonaClave: "e4", ServicioClave: "s:tirzepatida", Busqueda: "Tírze",
	})
	// antDesde, hasta, local, empleado, desde, servicio, busqueda
	if len(args) != 7 || args[4] != d("2026-11-01") || args[6] != "%tirze%" {
		t.Fatalf("args inesperados: %v", args)
	}
	for _, frag := range []string{"a.local_id = $3", "a.empleado_id = $4", "fecha_atencion >= $5", "fecha_atencion < $5",
		"f.servicio_clave = $6", "LIKE $7", "servicio_local", "minutos_servicio", columnasSQL} {
		if !strings.Contains(consulta, frag) {
			t.Fatalf("falta %q en la consulta", frag)
		}
	}
}
