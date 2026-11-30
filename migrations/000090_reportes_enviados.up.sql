-- Historial de los reportes periodicos (diario, semanal, mensual) enviados por correo. Sirve para no enviar dos
-- veces el mismo reporte automatico, reintentar los que fallaron y ver que se envio y cuando.
CREATE TABLE IF NOT EXISTS reportes_enviados (
    id             SERIAL PRIMARY KEY,
    tipo           VARCHAR(10)  NOT NULL,
    desde          DATE         NOT NULL,
    hasta          DATE         NOT NULL,
    -- AUTOMATICO: el job de las 22:00. MANUAL: reenviado desde el panel.
    origen         VARCHAR(12)  NOT NULL,
    -- ENVIANDO mientras se arma y envia; ENVIADO o ERROR al terminar.
    estado         VARCHAR(10)  NOT NULL,
    destinatario   VARCHAR(500) NOT NULL DEFAULT '',
    intentos       INT          NOT NULL DEFAULT 1,
    error          TEXT,
    solicitado_por VARCHAR(200),
    creado_en      TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    actualizado_en TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    enviado_en     TIMESTAMPTZ,

    CONSTRAINT chk_reportes_enviados_tipo   CHECK (tipo IN ('diario', 'semanal', 'mensual')),
    CONSTRAINT chk_reportes_enviados_origen CHECK (origen IN ('AUTOMATICO', 'MANUAL')),
    CONSTRAINT chk_reportes_enviados_estado CHECK (estado IN ('ENVIANDO', 'ENVIADO', 'ERROR')),
    CONSTRAINT chk_reportes_enviados_rango  CHECK (hasta >= desde)
);

-- Un solo envio automatico por reporte: el job lo reclama aqui antes de enviarlo.
CREATE UNIQUE INDEX IF NOT EXISTS uq_reportes_enviados_automatico
    ON reportes_enviados (tipo, desde) WHERE origen = 'AUTOMATICO';

CREATE INDEX IF NOT EXISTS idx_reportes_enviados_creado
    ON reportes_enviados (creado_en DESC, id DESC);

COMMENT ON TABLE reportes_enviados IS 'Envios por correo de los reportes periodicos en PDF y JSON.';
