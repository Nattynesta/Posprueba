# POS Public Alpha
Repositorio publico de soporte para el PDV. Builds locales mediante GitHub Actions; el nodo admin corre solo la terminal ligera.

## Backups recurrentes
- Backups automaticos en `~/.abarrotes-pdv/backups`
- Retencion configurable (dias)
- Salida a ruta sincronizable configurable (`remote_url`)

## Modo offline
- Cola offline en `~/.abarrotes-pdv/offline_queue`
- API para drenar cola al reconectar
- Indicadores de estado y `last_sync_at`

## Pestaña Config
- Accesible para admin en `/config`
- Configurar cron, retencion y remoto
- Acciones: Backup ahora, Sync ahora, Vaciar cola, Export full
- Terminal ligera:
- `curl -sS http://127.0.0.1:8080/api/admin/status`
- `curl -sS -X POST http://127.0.0.1:8080/api/admin/backup/run`
- `curl -sS -X POST http://127.0.0.1:8080/api/admin/sync/run`
- `curl -sS http://127.0.0.1:8080/api/admin/export/full -o pdv-export-full.tar.gz`

## GitHub Actions
- Carpeta `.github/workflows/`, triggers en cambios de `/pos/**` y en el workflow.
