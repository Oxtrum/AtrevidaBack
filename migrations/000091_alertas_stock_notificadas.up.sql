-- Items (por local) cuyo bajo stock ya se aviso por correo. Mientras un par item/local siga aqui no se vuelve a avisar;
-- cuando se repone (deja de estar en o bajo el minimo) se borra la fila y el proximo descenso avisa de nuevo.
CREATE TABLE IF NOT EXISTS alertas_stock_notificadas (
    item_id       INT         NOT NULL REFERENCES inventario_items(id) ON DELETE CASCADE,
    local_id      INT         NOT NULL REFERENCES locales(id) ON DELETE CASCADE,
    notificado_en TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (item_id, local_id)
);

COMMENT ON TABLE alertas_stock_notificadas IS 'Pares item/local con bajo stock ya notificado por correo; se borran al reponerse.';
