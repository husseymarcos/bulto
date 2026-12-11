# Deploy — Kamal en el VPS `bulbasaur` (`bulto.click`)

Bulto se despliega con [Kamal](https://kamal-deploy.org) (v2) en un solo VPS:

- **kamal-proxy** escucha en 80/443, termina TLS con Let's Encrypt y rutea por host (`bulto.click`) con chequeo de salud en `/up`.
- **web**: el binario Go sirviendo HTTP en el puerto 8000 del contenedor. Al arrancar corre `migrate --force` (ver `entrypoint.sh`).
- **worker**: `./app queue:work` (imports de catálogo, optimización de imágenes).
- **schedule**: `./app schedule:work` (hoy solo corre el `inspire` horario del scaffold; las tareas reales futuras van acá sin tocar infraestructura).
- **Volumen `bulto_storage` → `/app/storage`**: contiene la base SQLite (`database.sqlite`), las imágenes de producto (disco `public`), los archivos de importación (disco local), sesiones y caché. Todo el estado vive ahí.
- La imagen se construye **en la máquina de deploy** (cross-compile a `amd64`, sin emulación) y se publica en GHCR (`ghcr.io/husseymarcos/bulto`); el VPS solo la descarga. Esto importa: `bulbasaur` tiene ~3,7 GB de RAM y el disco estaba al 89 % al momento de escribir esto — no hay que compilar nada ahí.

Toda la configuración está en [`config/deploy.yml`](../config/deploy.yml). El dominio aparece en dos lugares: `proxy.host` y `env.clear.APP_URL`. Para cambiar de dominio se tocan esos dos valores, se apunta el DNS y se redeploya.

## Antes del primer deploy

### 1. Dominio y DNS

1. Comprá el dominio (`bulto.click`, comprado en Vercel).
2. Vercel registra el dominio con Vercel DNS como nameservers. En Vercel → **Domains → `bulto.click` → DNS Records**, creá:
   - `A` — nombre vacío (apex) → IP pública del VPS
   - `A` — `www` → misma IP (opcional por ahora; ver abajo)
   - TTL 60–300 mientras se prueba la propagación.

   El dominio **no** tiene que estar asignado a un proyecto de Vercel: si lo está, Vercel agrega sus propios registros `ALIAS`/`A` al apex que pisan el nuestro. Con la CLI es lo mismo:

   ```sh
   vercel dns add bulto.click '' A 178.105.175.165
   vercel dns ls bulto.click
   dig +short bulto.click        # tiene que devolver la IP del VPS
   ```
3. Verificá que la IP pública es la actual (puede cambiar si se recrea el VPS):

   ```sh
   ssh bulbasaur 'curl -4 ifconfig.me'
   ```

   Al momento de escribir esto era `178.105.175.165`. El certificado de Let's Encrypt solo se emite si el DNS ya resuelve al VPS y los puertos 80/443 están abiertos (revisá el firewall cloud de Hetzner si aplica).

   `www` queda fuera del `proxy.host` a propósito: kamal-proxy pide un certificado único para todos los hosts listados, y si un host no resuelve, la emisión falla entera. Cuando `www` resuelva, sumalo a `proxy.hosts` (o dejá solo el apex y que `www` no responda).

### 2. Espacio en disco del VPS

El disco de `bulbasaur` estaba al 89 % (32 GB usados, ~4 GB libres). Antes del primer `kamal setup`, revisá qué ocupa y liberá lo viejo:

```sh
ssh bulbasaur 'docker system df'
ssh bulbasaur 'docker image prune -a'   # solo si sabés que no rompe otros proyectos del VPS
```

Kamal deja imágenes de versiones anteriores en cada deploy; `kamal prune` las limpia periódicamente.

### 3. Registro de imágenes (GHCR)

Creá un personal access token de GitHub con permiso `write:packages` (y `read:packages`). Ese token es `KAMAL_REGISTRY_PASSWORD`.

### 4. Secrets de producción

```sh
cp .env.production.example .env.production
# APP_KEY: go run . key:generate --show   (clave nueva, solo para producción)
# KAMAL_REGISTRY_PASSWORD: el token de GHCR del paso anterior
```

`.env.production` está gitignoreado. `.kamal/secrets` (commiteado) solo referencia variables del shell (`$APP_KEY`), así que antes de deployar se cargan en el entorno:

```sh
set -a; source .env.production; set +a
```

## Deploy

Commiteá antes de deployar: Kamal versiona la imagen con el SHA de `HEAD`, y un árbol sucio construía código no commiteado bajo el tag de un commit anterior.

```sh
# Primera vez: instala Docker si falta, levanta kamal-proxy, sube el entorno y deploya.
kamal setup

# Siguientes veces:
kamal deploy
```

El primer acceso es `https://bulto.click/register`: la cuenta que se crea ahí recibe su propio workspace. **No se siembra la demo en producción** (`migrate:fresh --seed` es solo local).

## Verificación y operación

```sh
curl -I https://bulto.click/up                    # 200 cuando web está sano

kamal app logs                                    # logs de web
kamal app logs -r worker                          # logs del worker de colas
kamal proxy logs                                  # logs del proxy

kamal redeploy                                    # redeploy sin bootstrap
kamal rollback VERSION                            # volver a una versión anterior
kamal prune                                       # limpiar imágenes/contenedores viejos
kamal shell                                       # shell en el contenedor web en curso
```

Notas:

- **Migrations**: corren al arrancar cada contenedor web nuevo (`entrypoint.sh`). Si fallan, el contenedor sale con error y kamal-proxy sigue sirviendo la versión anterior.
- **Trust proxies**: la app confía en `X-Forwarded-*` solo desde rangos privados (`bootstrap/app.go`), y kamal-proxy los reenvía porque `forward_headers: true` está explícito en `deploy.yml` (con SSL activado, Kamal los descarta por defecto). Sin esto, el throttle por IP del login y de los links `/c/{token}` contaría la IP del proxy, no la del visitante.
- **SSH**: `deploy.yml` usa el alias local `bulbasaur` de `~/.ssh/config`. Si el check interactivo de Tailscale SSH molesta a Kamal (no-interactivo), reemplazá `bulbasaur` por la IP pública en los tres roles.
- **Redis no se usa en producción**: sesión, caché y colas van en la misma SQLite (`SESSION_DRIVER` / `CACHE_STORE` / `QUEUE_CONNECTION` = `database` en `deploy.yml`).

## Backup

Todo el estado está en el volumen `bulto_storage`. Backup manual de la base:

```sh
ssh bulbasaur 'docker run --rm -v bulto_storage:/storage alpine \
  sh -c "mkdir -p /storage/backups && cp /storage/database.sqlite /storage/backups/db-$(date +%F-%H%M).sqlite"'

scp bulbasaur:/var/lib/docker/volumes/bulto_storage/_data/backups/db-*.sqlite ./backups/
```

Para backups automáticos habría que sumar un accessory o un job tipo Litestream/S3; para el MVP alcanza el comando manual (SQLite es un solo archivo, idealmente copiarla sin escrituras en curso: el `cp` dentro del volumen es consistente en la práctica para un catálogo de este tamaño, pero un dump con la app parada es la opción más segura).
