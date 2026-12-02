package services

// Se omite salvo que se defina TRASTIENDA_TEST_DB (ver trastienda_integration_test.go):
//
//	TRASTIENDA_TEST_DB=atrevida_rrhhtest go test ./services -run RRHHPlanillaCategoria -v

import (
	"testing"

	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"
)

// Si alguien desactiva la categoria "Sueldos y personal" desde el panel, la planilla (y el reporte automatico que la
// genera) no debe fallar con "null value in column categoria_id": usa la categoria igual.
func TestRRHHPlanillaCategoriaSueldosDesactivada(t *testing.T) {
	env := setupTrastienda(t)
	svc := NewRRHHService(pgsqlrepo.NewRRHHRepo(env.db), env.cfgSvc)
	cfg, _ := env.cfgSvc.Snapshot()

	var ids []int
	if err := env.db.Select(&ids, `UPDATE categorias_financieras SET activo = FALSE
		WHERE LOWER(nombre) = 'sueldos y personal' AND activo RETURNING id`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, id := range ids {
			_, _ = env.db.Exec(`UPDATE categorias_financieras SET activo = TRUE WHERE id = $1`, id)
		}
	})

	dia := 1
	emp, err := svc.CrearEmpleado(EmpleadoInput{
		Nombre: "Andrea", Apellido: "Alba" + env.sufijo, SueldoBase: 3000, DiaPago: &dia, LocalID: &env.localID,
		FechaIngreso: primerDiaMes(cfg.Hoy()).Format("2006-01-02"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GenerarHoy(); err != nil {
		t.Fatalf("la planilla no debe fallar con la categoria desactivada: %v", err)
	}
	var n int
	if err := env.db.Get(&n, `SELECT COUNT(*) FROM movimientos_financieros m JOIN planillas p ON p.id = m.planilla_id
		WHERE p.empleado_id = $1 AND m.categoria_id IS NOT NULL`, emp.ID); err != nil || n == 0 {
		t.Fatalf("la planilla debe tener su egreso con categoria: n=%d err=%v", n, err)
	}
}
