// UI strings. Every key must exist in every locale (checked by `npm run check`
// through the Messages type).
const en = {
	'app.title': 'hs-panel',
	'nav.language': 'Language',
	'health.title': 'Health',
	'health.loading': 'Checking…',
	'health.ok': 'All systems operational',
	'health.degraded': 'Degraded',
	'health.unreachable': 'Panel API unreachable',
	'health.grpc': 'Headscale gRPC',
	'health.database': 'Headscale database',
	'health.dbReadonly': 'Read-only database',
	'health.version': 'Headscale version',
	'health.latency': 'gRPC latency',
	'health.panelVersion': 'Panel version',
	'health.nodes': 'nodes',
	'health.notConfigured': 'not configured',
	'common.ok': 'OK',
	'common.error': 'Error',
	'common.refresh': 'Refresh'
} as const;

export type MessageKey = keyof typeof en;
export type Messages = Record<MessageKey, string>;

const tr: Messages = {
	'app.title': 'hs-panel',
	'nav.language': 'Dil',
	'health.title': 'Sağlık',
	'health.loading': 'Kontrol ediliyor…',
	'health.ok': 'Tüm sistemler çalışıyor',
	'health.degraded': 'Sorun var',
	'health.unreachable': 'Panel API’sine ulaşılamıyor',
	'health.grpc': 'Headscale gRPC',
	'health.database': 'Headscale veritabanı',
	'health.dbReadonly': 'Salt okunur veritabanı',
	'health.version': 'Headscale sürümü',
	'health.latency': 'gRPC gecikmesi',
	'health.panelVersion': 'Panel sürümü',
	'health.nodes': 'düğüm',
	'health.notConfigured': 'ayarlı değil',
	'common.ok': 'Tamam',
	'common.error': 'Hata',
	'common.refresh': 'Yenile'
};

export const locales = { en, tr } satisfies Record<string, Messages>;
export type Locale = keyof typeof locales;
