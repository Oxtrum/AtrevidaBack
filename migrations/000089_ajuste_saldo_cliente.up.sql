-- Ajuste de saldo: saldo a favor que un cliente ya tenia antes de que existiera la cuenta. Es un abono (suma al saldo
-- disponible y puede cubrir cargos), pero NO es un ingreso: no entra en caja, ventas, finanzas ni reportes de dinero.
-- Se distingue con es_ajuste; el dinero real se conto cuando el cliente lo entrego, antes del sistema.
ALTER TABLE pagos
    ADD COLUMN IF NOT EXISTS es_ajuste     BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS motivo_ajuste TEXT;

-- Un ajuste no entro por ningun metodo: su tipo_pago es 'ajuste' y ese valor es solo de los ajustes. Se amplia la
-- lista cerrada de la migracion 000074 con ese valor; services.TiposPago (lo que el cajero puede elegir) no cambia.
ALTER TABLE pagos DROP CONSTRAINT IF EXISTS chk_pagos_tipo_pago;
ALTER TABLE pagos
    ADD CONSTRAINT chk_pagos_tipo_pago
        CHECK (tipo_pago IN ('efectivo', 'tarjeta', 'qr', 'transferencia', 'ajuste'));

-- Un ajuste es un abono, siempre dice por que se hizo y es el unico pago con tipo_pago 'ajuste'.
ALTER TABLE pagos
    ADD CONSTRAINT chk_pagos_ajuste_es_abono CHECK (NOT es_ajuste OR es_abono),
    ADD CONSTRAINT chk_pagos_ajuste_tipo     CHECK (es_ajuste = (tipo_pago = 'ajuste')),
    ADD CONSTRAINT chk_pagos_ajuste_motivo   CHECK (NOT es_ajuste OR (motivo_ajuste IS NOT NULL AND BTRIM(motivo_ajuste) <> ''));

COMMENT ON COLUMN pagos.es_ajuste IS
    'Ajuste de saldo: saldo a favor previo a la cuenta del cliente. Suma al saldo disponible pero no es un ingreso.';
COMMENT ON COLUMN pagos.motivo_ajuste IS
    'Por que se ajusto el saldo (requerido cuando es_ajuste).';
