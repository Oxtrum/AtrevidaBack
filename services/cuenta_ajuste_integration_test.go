package services

// Un ajuste de saldo es saldo a favor previo a la cuenta: suma al saldo disponible y puede cubrir cargos, pero no es
// un ingreso. Comprueba contra una BD real que ninguna consulta de dinero lo cuenta.
//
//	TRASTIENDA_TEST_DB=atrevida_migtest go test ./services -run TrastiendaCuentaAjuste -v

import (
	"strings"
	"testing"
	"time"

	repository "atrevida-agenda-api/repositories"
	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"
)

func TestTrastiendaCuentaAjusteSumaSaldoPeroNoEsIngreso(t *testing.T) {
	e := setupCuenta(t)
	hoy := time.Now()
	desde, hasta := hoy.AddDate(0, 0, -1), hoy.AddDate(0, 0, 1)
	pagos := pgsqlrepo.NewPagosRepo(e.db)

	ventasAntes, err := e.finRepo.VentasPeriodo(desde, hasta, &e.localID)
	if err != nil {
		t.Fatal(err)
	}

	codigo, err := e.svc.CrearAjuste(CrearAjusteInput{
		ClienteID: e.clienteID, LocalID: e.localID, LocalNombre: e.localName, Monto: 300,
		Motivo: "Saldo registrado antes del sistema", Cajero: CajeroAuditoriaInput{Nombre: "Prueba"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Suma al saldo disponible y se ve en la cuenta como ajuste, con su motivo.
	cta, err := e.svc.Obtener(e.clienteID, false)
	if err != nil {
		t.Fatal(err)
	}
	if cta.Saldo.Disponible != 300 || len(cta.Abonos) != 1 {
		t.Fatalf("cuenta = %+v", cta)
	}
	if ab := cta.Abonos[0]; !ab.EsAjuste || ab.TipoPago != "ajuste" || ab.MotivoAjuste != "Saldo registrado antes del sistema" || ab.SinAplicar != 300 {
		t.Fatalf("abono = %+v", ab)
	}

	// No es un ingreso: ni ventas del periodo, ni libro de caja, ni resumen de pagos, ni listado de pagos.
	ventasDespues, err := e.finRepo.VentasPeriodo(desde, hasta, &e.localID)
	if err != nil {
		t.Fatal(err)
	}
	if ventasDespues != ventasAntes {
		t.Fatalf("VentasPeriodo %v -> %v: el ajuste no es un ingreso", ventasAntes, ventasDespues)
	}
	flujo, _, err := e.finRepo.ListFlujo(pgsqlrepo.FiltroFlujo{Desde: desde, Hasta: hasta, LocalID: &e.localID})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range flujo {
		if f.Codigo == codigo {
			t.Fatalf("el ajuste aparece en el flujo de caja: %+v", f)
		}
	}
	resumen, err := pagos.GetResumenPagos(repository.FiltroResumenPagos{FechaDesde: desde, FechaHasta: hasta, Local: e.localName})
	if err != nil {
		t.Fatal(err)
	}
	for _, tipo := range resumen.Tipos {
		if tipo.TipoPago == "sin_tipo" && tipo.CantidadPagos > 0 {
			t.Fatalf("el ajuste aparece en el resumen de pagos por tipo: %+v", tipo)
		}
	}
	listado, err := pagos.GetPagos(repository.FiltroPagos{CodigoPago: codigo})
	if err != nil {
		t.Fatal(err)
	}
	if len(listado) != 0 {
		t.Fatalf("el ajuste no debe listarse junto a las ventas: %+v", listado)
	}
	pagosReporte, err := repoReporteClientes(e).PagosParaReporte(desde, hasta)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pagosReporte {
		if p.ClienteID != nil && *p.ClienteID == e.clienteID {
			t.Fatalf("el ajuste cuenta como ingreso del cliente en el reporte: %+v", p)
		}
	}

	// Cubre cargos como cualquier saldo: el cobro con saldo no mueve dinero nuevo.
	cargo := e.cargo("SERVICIO", "Masaje", 120)
	res, err := e.svc.Cobrar(CobrarInput{
		ClienteID: e.clienteID, LocalID: e.localID, LocalNombre: e.localName, CargoIDs: []int{cargo}, UsarSaldo: true,
		Cajero: CajeroAuditoriaInput{Nombre: "Prueba"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.CodigoPago != "" || res.Plan.UsaSaldo != 120 || res.Plan.NuevoPago != 0 {
		t.Fatalf("cobro = %+v", res)
	}
	if disp, por, deuda := e.cuenta(); disp != 180 || por != 0 || deuda != 0 {
		t.Fatalf("tras cobrar con el ajuste = disponible %v por pagar %v deuda %v", disp, por, deuda)
	}
	if cta, _ := e.svc.Obtener(e.clienteID, false); cta.Cargos[0].Pagos[0].TipoPago != "ajuste" {
		t.Fatalf("el cargo debe decir que se cubrio con un ajuste: %+v", cta.Cargos[0].Pagos)
	}
	if v, _ := e.finRepo.VentasPeriodo(desde, hasta, &e.localID); v != ventasAntes {
		t.Fatalf("cobrar con un ajuste no es un ingreso: VentasPeriodo %v -> %v", ventasAntes, v)
	}

	// Anular el ajuste libera lo que cubrio: el cargo vuelve a quedar pendiente y el saldo queda en 0.
	if err := pagos.DeletePago(codigo, repository.ConsumoActor{}); err != nil {
		t.Fatal(err)
	}
	if disp, por, deuda := e.cuenta(); disp != 0 || por != 120 || deuda != 120 {
		t.Fatalf("tras anular el ajuste = disponible %v por pagar %v deuda %v", disp, por, deuda)
	}
}

func TestTrastiendaCuentaAjusteExigeMotivoEnLaBase(t *testing.T) {
	e := setupCuenta(t)
	_, err := e.db.Exec(`INSERT INTO pagos (local_id, local_nombre, cliente_id, cliente_nombre, subtotal, total_final, estado, tipo_pago, nombre_cajero, es_abono, es_ajuste)
		VALUES ($1, $2, $3, 'X', 10, 10, 'PAGADO', 'ajuste', 'P', TRUE, TRUE)`, e.localID, e.localName, e.clienteID)
	if err == nil || !strings.Contains(err.Error(), "chk_pagos_ajuste_motivo") {
		t.Fatalf("un ajuste sin motivo debe rechazarlo la base: %v", err)
	}
	_, err = e.db.Exec(`INSERT INTO pagos (local_id, local_nombre, cliente_nombre, subtotal, total_final, estado, tipo_pago, nombre_cajero, es_ajuste, motivo_ajuste)
		VALUES ($1, $2, 'X', 10, 10, 'PAGADO', 'ajuste', 'P', TRUE, 'x')`, e.localID, e.localName)
	if err == nil || !strings.Contains(err.Error(), "chk_pagos_ajuste_es_abono") {
		t.Fatalf("un ajuste que no es abono debe rechazarlo la base: %v", err)
	}
}

func repoReporteClientes(e *cuentaEnv) *pgsqlrepo.ReporteClientesRepo {
	return pgsqlrepo.NewReporteClientesRepo(e.db)
}

func TestTrastiendaCuentaAjusteEsElUnicoPagoConMetodoAjuste(t *testing.T) {
	e := setupCuenta(t)
	_, err := e.db.Exec(`INSERT INTO pagos (local_id, local_nombre, cliente_nombre, subtotal, total_final, estado, tipo_pago, nombre_cajero)
		VALUES ($1, $2, 'X', 10, 10, 'PAGADO', 'ajuste', 'P')`, e.localID, e.localName)
	if err == nil || !strings.Contains(err.Error(), "chk_pagos_ajuste_tipo") {
		t.Fatalf("una venta con metodo 'ajuste' debe rechazarla la base: %v", err)
	}
}
