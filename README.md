<p align="center">
  <img src="public/icon-512.png" alt="Ícono de la app Bulto — dragón Night Flight" width="160" />
</p>

<h1 align="center">Bulto</h1>

<p align="center">
  <strong>Catálogo mayorista B2B privado y centro de vendedores para importadores y distribuidores.</strong><br/>
  Laravel for Go · Inertia.js + React + TypeScript + Tailwind · SQLite
</p>

---

## ¿Por qué Bulto?

Los mayoristas todavía venden con **listas de precios en PDF y Excel de 40MB por WhatsApp**. Las plataformas de e-commerce genéricas (Shopify, TiendaNube, WooCommerce) están pensadas para el checkout público B2C, no para el comercio mayorista: los precios tienen que ser confidenciales, los productos se venden por nivel de empaque, los precios cambian con cada movimiento del tipo de cambio o cada contenedor que llega, y las ventas se cierran con un vendedor de carne y hueso por WhatsApp.

**Bulto** reemplaza el PDF desactualizado por un catálogo vivo, privado y que entiende de empaques:
- **Catálogos privados en vivo**: importá SKUs desde Excel/CSV; al actualizar una lista de precios se actualizan al instante todos los links compartidos. Cada link usa un token imposible de adivinar, un PIN opcional agrega una barrera más, y la lista de precios asignada (`Distribuidor`, `Mayorista`, `Sin precios`) define qué precios ven los compradores.
- **Precios por nivel de empaque**: las cantidades se ajustan a múltiplos de *unidad / caja / bulto* con pedido mínimo (MOQ), y los subtotales por unidad vs. caja/bulto quedan claros.
- **Carritos de cotización por WhatsApp**: "Enviar pedido por WhatsApp" guarda un `QuoteRequest` y abre un mensaje de pedido precargado para el vendedor asignado (o el número del espacio de trabajo) para que el comprador lo envíe.
- **Links de vendedores independientes**: los vendedores tienen su propio login, arman mini-catálogos (*selecciones*) para cada comprador y comparten links `/c/{token}` con vistas previas limpias en WhatsApp. Cada pedido y cada visita se atribuyen al vendedor.
- **Analítica de intención de compra**: aperturas del catálogo, búsquedas, vistas de producto y envíos de cotización por link; las vistas y cotizaciones por SKU destacan los productos con muchas vistas y cero cotizaciones.

## Stack

| Capa | Tecnología | Rol |
|---|---|---|
| **Backend + BD** | [Laravel for Go](https://laravel.com/go) (SQLite) | Un único binario de Go: ORM, migraciones, autenticación, colas, aislamiento por espacio de trabajo, roles admin vs. vendedor |
| **Frontend** | **Inertia.js** (React/TS) + Tailwind CSS | Panel de administración, centro de vendedores y catálogo público para compradores pensado primero para móvil (`/c/{token}`) con etiquetas OG renderizadas en el servidor |
| **Núcleo de dominio** | Go puro (`internal/catalog/`) | Cálculos de niveles de empaque, ajuste a MOQ, resolución de listas de precios y formato de cotizaciones para WhatsApp, todo en unidades menores enteras |
| **Deploy** | Kamal en un VPS | Roles web + worker + schedule, archivo SQLite y uploads en un volumen persistente (`bulto_storage`); ver [`docs/DEPLOY.md`](docs/DEPLOY.md) |

## Documentación

- [`AGENTS.md`](AGENTS.md) — Convenciones del framework, comandos, invariantes de dominio y skills de Laravel Go incluidas (`.agents/skills/`).
- [`docs/PRODUCT_SPEC.md`](docs/PRODUCT_SPEC.md) — Alcance del producto, clientes objetivo, funcionalidades del MVP, lo que queda fuera y hoja de ruta por fases.
- [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) — Modelo de datos central, estructura de paquetes, invariantes de precios y checklist de verificación de PRs.
- [`docs/BRANDING.md`](docs/BRANDING.md) — Paleta, tono de voz y dirección de la mascota dragón.
- [`docs/DEPLOY.md`](docs/DEPLOY.md) — Deploy con Kamal en el VPS (dominio, DNS, secrets, operación y backup).
- **GitHub Issues** — Etapas de implementación ordenadas según la hoja de ruta.

## Configuración local

```sh
# Copiar el archivo de entorno si no existe
cp -n .env.example .env

# Generar una clave de la app, luego migrar y cargar datos de demo
laravel key:generate
laravel migrate:fresh --seed

# Iniciar el servidor web, el worker de colas y el servidor de desarrollo de Vite
npm run dev
```

El seed de demo crea **Distribuidora Andina** con un catálogo con precios, cinco links de catálogo y
60 días de actividad de compradores. Iniciá sesión en `/login` con `admin@bulto.test` (admin) o
`vendedor@bulto.test` (vendedor); la contraseña es `password`. Las cuentas nuevas creadas en `/register`
reciben su propio espacio de trabajo.

## Verificación

La CI (`.github/workflows/ci.yml`) ejecuta esto en cada pull request:

```sh
gofmt -l .
DATABASE_URL=sqlite:storage/database.sqlite go test ./...
go vet ./...
npm run types:check
npm run check
npm run build
```
