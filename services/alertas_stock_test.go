package services

import (
	"errors"
	"strings"
	"testing"

	"atrevida-agenda-api/models"
	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"
)

type fuenteStockFake struct{ items []models.InventarioItem }

func (f *fuenteStockFake) ItemsBajoStockPorLocal(*int) ([]models.InventarioItem, error) {
	return f.items, nil
}

// registroStockFake imita alertas_stock_notificadas: olvida lo repuesto y devuelve solo lo nuevo.
type registroStockFake struct{ avisados map[pgsqlrepo.ParStock]bool }

func (r *registroStockFake) Reclamar(bajos []pgsqlrepo.ParStock) ([]pgsqlrepo.ParStock, error) {
	actual := map[pgsqlrepo.ParStock]bool{}
	nuevos := []pgsqlrepo.ParStock{}
	for _, p := range bajos {
		actual[p] = true
		if !r.avisados[p] {
			r.avisados[p] = true
			nuevos = append(nuevos, p)
		}
	}
	for p := range r.avisados {
		if !actual[p] {
			delete(r.avisados, p)
		}
	}
	return nuevos, nil
}

func (r *registroStockFake) Liberar(pares []pgsqlrepo.ParStock) error {
	for _, p := range pares {
		delete(r.avisados, p)
	}
	return nil
}

type correoStockFake struct {
	enviados []MensajeCorreo
	err      error
}

func (c *correoStockFake) Enviar(m MensajeCorreo) error {
	if c.err != nil {
		return c.err
	}
	c.enviados = append(c.enviados, m)
	return nil
}

func itemBajo(id, localID int, nombre, local string, stock float64) models.InventarioItem {
	return models.InventarioItem{ID: id, Nombre: nombre, UnidadMedida: "ML", StockActual: stock, StockMinimo: 500, LocalID: &localID, LocalNombre: &local}
}

func nuevoServicioStock(items ...models.InventarioItem) (*AlertasStockService, *fuenteStockFake, *correoStockFake) {
	fuente := &fuenteStockFake{items: items}
	correo := &correoStockFake{}
	s := NewAlertasStockService(fuente, &registroStockFake{avisados: map[pgsqlrepo.ParStock]bool{}})
	s.Correo = correo
	s.Destinatarios = []string{"dueno@example.com"}
	return s, fuente, correo
}

func TestAlertasStockAvisaUnaSolaVezYRearmaAlReponer(t *testing.T) {
	gel := itemBajo(1, 1, "Gel conductor", "PASEO ARANJUEZ", 350)
	s, fuente, correo := nuevoServicioStock(gel)

	if n, err := s.Revisar(); err != nil || n != 1 || len(correo.enviados) != 1 {
		t.Fatalf("la primera vez debe avisar: n=%d err=%v correos=%d", n, err, len(correo.enviados))
	}
	// Sigue bajo y nadie repone: no debe volver a escribir.
	for i := 0; i < 3; i++ {
		if n, err := s.Revisar(); err != nil || n != 0 || len(correo.enviados) != 1 {
			t.Fatalf("no debe repetir el aviso: n=%d err=%v correos=%d", n, err, len(correo.enviados))
		}
	}
	// Se repone: deja de estar bajo, no se avisa nada.
	fuente.items = nil
	if n, _ := s.Revisar(); n != 0 || len(correo.enviados) != 1 {
		t.Fatalf("al reponer no se avisa: n=%d correos=%d", n, len(correo.enviados))
	}
	// Vuelve a bajar: avisa de nuevo.
	fuente.items = []models.InventarioItem{gel}
	if n, err := s.Revisar(); err != nil || n != 1 || len(correo.enviados) != 2 {
		t.Fatalf("al volver a bajar debe avisar de nuevo: n=%d err=%v correos=%d", n, err, len(correo.enviados))
	}
}

func TestAlertasStockSoloAvisaLoNuevoEnUnCorreo(t *testing.T) {
	gel := itemBajo(1, 1, "Gel conductor", "PASEO ARANJUEZ", 350)
	s, fuente, correo := nuevoServicioStock(gel)
	if _, err := s.Revisar(); err != nil {
		t.Fatal(err)
	}
	// Baja otro item y el mismo item en otro local; el gel de Aranjuez ya estaba avisado.
	fuente.items = []models.InventarioItem{
		gel,
		itemBajo(1, 2, "Gel conductor", "SAN MARTIN", 100),
		itemBajo(2, 1, "Guantes", "PASEO ARANJUEZ", 0),
	}
	n, err := s.Revisar()
	if err != nil || n != 2 || len(correo.enviados) != 2 {
		t.Fatalf("debe avisar los 2 nuevos en un solo correo: n=%d err=%v correos=%d", n, err, len(correo.enviados))
	}
	m := correo.enviados[1]
	if !strings.Contains(m.Asunto, "2 items") {
		t.Errorf("asunto inesperado: %q", m.Asunto)
	}
	if !strings.Contains(m.Texto, "SAN MARTIN") || !strings.Contains(m.Texto, "Guantes") {
		t.Errorf("faltan los items nuevos en el cuerpo:\n%s", m.Texto)
	}
	if strings.Contains(m.Texto, "quedan 350 ml") {
		t.Errorf("no debe repetir el item ya avisado:\n%s", m.Texto)
	}
}

func TestAlertasStockSiFallaElCorreoReintentaDespues(t *testing.T) {
	s, _, correo := nuevoServicioStock(itemBajo(1, 1, "Gel conductor", "PASEO ARANJUEZ", 350))
	correo.err = errors.New("smtp caido")
	if n, err := s.Revisar(); err == nil || n != 0 {
		t.Fatalf("debe devolver el error del correo: n=%d err=%v", n, err)
	}
	correo.err = nil
	if n, err := s.Revisar(); err != nil || n != 1 || len(correo.enviados) != 1 {
		t.Fatalf("tras el fallo debe reintentar y avisar: n=%d err=%v correos=%d", n, err, len(correo.enviados))
	}
}

func TestAlertasStockSinCorreoNoMarcaNada(t *testing.T) {
	s, _, correo := nuevoServicioStock(itemBajo(1, 1, "Gel conductor", "PASEO ARANJUEZ", 350))
	s.Destinatarios = nil
	if n, err := s.Revisar(); err != nil || n != 0 {
		t.Fatalf("sin destinatarios no hace nada: n=%d err=%v", n, err)
	}
	// Cuando se configura, avisa lo que estaba pendiente.
	s.Destinatarios = []string{"dueno@example.com"}
	if n, _ := s.Revisar(); n != 1 || len(correo.enviados) != 1 {
		t.Fatalf("al configurarse debe avisar lo pendiente: n=%d correos=%d", n, len(correo.enviados))
	}
}

func TestAlertasStockDeshabilitado(t *testing.T) {
	s, _, correo := nuevoServicioStock(itemBajo(1, 1, "Gel conductor", "PASEO ARANJUEZ", 350))
	s.Habilitado = false
	if n, err := s.Revisar(); err != nil || n != 0 || len(correo.enviados) != 0 {
		t.Fatalf("deshabilitado no avisa: n=%d err=%v correos=%d", n, err, len(correo.enviados))
	}
}
