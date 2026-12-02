package services

import (
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"

	"atrevida-agenda-api/models"
	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"
)

// fuenteBajoStock lista los items en o bajo el minimo por local; lo cumple *pgsqlrepo.InventarioRepo.
type fuenteBajoStock interface {
	ItemsBajoStockPorLocal(localID *int) ([]models.InventarioItem, error)
}

// registroAlertasStock recuerda que ya se aviso; lo cumple *pgsqlrepo.AlertasStockRepo.
type registroAlertasStock interface {
	Reclamar(bajos []pgsqlrepo.ParStock) ([]pgsqlrepo.ParStock, error)
	Liberar(pares []pgsqlrepo.ParStock) error
}

// AlertasStockService avisa por correo cuando un item pasa a estar en o bajo su stock minimo en un local.
//
// Avisa una sola vez por item y local: mientras siga bajo no vuelve a escribir, aunque nadie lo reponga. Cuando el
// stock sube por encima del minimo se "rearma" y el siguiente descenso avisa de nuevo. Lo ya avisado vive en la base
// (alertas_stock_notificadas), no en memoria, porque el Lambda no conserva estado entre invocaciones.
type AlertasStockService struct {
	fuente   fuenteBajoStock
	registro registroAlertasStock
	// Correo envia el aviso; sin configurar no se avisa ni se marca nada (queda pendiente hasta que haya correo).
	Correo EnviadorCorreo
	// Destinatarios del aviso (los mismos de los reportes: REPORTES_DESTINO).
	Destinatarios []string
	// Habilitado apaga el aviso (ALERTAS_STOCK_HABILITADO=false).
	Habilitado bool

	avisoConfig sync.Once
}

func NewAlertasStockService(fuente fuenteBajoStock, registro registroAlertasStock) *AlertasStockService {
	return &AlertasStockService{fuente: fuente, registro: registro, Habilitado: true}
}

// listoParaEnviar dice si hay cuenta de correo y destinatarios; si no, avisa una vez en el log.
func (s *AlertasStockService) listoParaEnviar() bool {
	configurado := false
	if smtpCorreo, ok := s.Correo.(*SMTPCorreo); ok {
		configurado = smtpCorreo.Config.Configurado()
	} else if s.Correo != nil {
		configurado = true
	}
	if configurado && len(s.Destinatarios) > 0 {
		return true
	}
	s.avisoConfig.Do(func() {
		log.Printf("[alertas-stock] sin correo o sin destinatarios (SMTP_USER, SMTP_APP_PASSWORD, REPORTES_DESTINO): no se avisa el bajo stock")
	})
	return false
}

// Revisar compara el bajo stock de ahora con lo ya avisado y envia un solo correo con lo que es nuevo. Devuelve
// cuantos items avisó. Es seguro llamarlo cuantas veces haga falta y desde varios procesos a la vez: lo que ya se
// aviso no se repite. Si el correo falla, lo nuevo queda sin marcar y el proximo intento lo vuelve a intentar.
func (s *AlertasStockService) Revisar() (int, error) {
	if !s.Habilitado || !s.listoParaEnviar() {
		return 0, nil
	}
	items, err := s.fuente.ItemsBajoStockPorLocal(nil)
	if err != nil {
		return 0, err
	}
	bajos := make([]pgsqlrepo.ParStock, 0, len(items))
	for _, it := range items {
		if it.LocalID != nil {
			bajos = append(bajos, pgsqlrepo.ParStock{ItemID: it.ID, LocalID: *it.LocalID})
		}
	}
	nuevos, err := s.registro.Reclamar(bajos)
	if err != nil {
		return 0, err
	}
	if len(nuevos) == 0 {
		return 0, nil
	}
	esNuevo := make(map[pgsqlrepo.ParStock]bool, len(nuevos))
	for _, p := range nuevos {
		esNuevo[p] = true
	}
	avisar := make([]models.InventarioItem, 0, len(nuevos))
	for _, it := range items {
		if it.LocalID != nil && esNuevo[pgsqlrepo.ParStock{ItemID: it.ID, LocalID: *it.LocalID}] {
			avisar = append(avisar, it)
		}
	}
	if err := s.Correo.Enviar(MensajeCorreo{
		Para: s.Destinatarios, Asunto: asuntoBajoStock(avisar), Texto: textoBajoStock(avisar),
	}); err != nil {
		if errLiberar := s.registro.Liberar(nuevos); errLiberar != nil {
			log.Printf("[alertas-stock] %v", errLiberar)
		}
		return 0, fmt.Errorf("no se pudo enviar el aviso de bajo stock: %w", err)
	}
	log.Printf("[alertas-stock] aviso enviado: %d item(s) con bajo stock", len(avisar))
	return len(avisar), nil
}

func asuntoBajoStock(items []models.InventarioItem) string {
	if len(items) == 1 {
		return "[Atrevida] Bajo stock: " + items[0].Nombre
	}
	return fmt.Sprintf("[Atrevida] Bajo stock: %d items", len(items))
}

func cantidadTexto(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

// textoBajoStock lista los items agrupados por local, en el orden recibido (local, item).
func textoBajoStock(items []models.InventarioItem) string {
	var b strings.Builder
	if len(items) == 1 {
		b.WriteString("Se detectó 1 item con bajo stock:\n")
	} else {
		fmt.Fprintf(&b, "Se detectaron %d items con bajo stock:\n", len(items))
	}
	local := ""
	primero := true
	for _, it := range items {
		nombreLocal := ""
		if it.LocalNombre != nil {
			nombreLocal = *it.LocalNombre
		}
		if primero || nombreLocal != local {
			fmt.Fprintf(&b, "\n%s\n", nombreLocal)
			local, primero = nombreLocal, false
		}
		unidad := strings.ToLower(strings.TrimSpace(it.UnidadMedida))
		fmt.Fprintf(&b, "  - %s: quedan %s %s (mínimo %s)\n", it.Nombre, cantidadTexto(it.StockActual), unidad, cantidadTexto(it.StockMinimo))
	}
	b.WriteString("\nEste aviso se envía una sola vez por item y local. Volverá a avisar solo si se repone y luego vuelve a bajar.\n")
	return b.String()
}
