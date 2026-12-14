// Page size shared by all long lists, remembered in localStorage.
// 0 means "show everything".

export const pageSizes = [20, 50, 100, 0] as const;
const STORAGE_KEY = 'hs-panel.pageSize';

function saved(): number {
	const raw = typeof localStorage !== 'undefined' ? localStorage.getItem(STORAGE_KEY) : null;
	const v = raw === null ? NaN : Number(raw); // Number(null) would be 0, i.e. "all"
	return (pageSizes as readonly number[]).includes(v) ? v : 20;
}

export const pager = $state({ size: saved() });

export function setPageSize(n: number) {
	pager.size = n;
	localStorage.setItem(STORAGE_KEY, String(n));
}

/** The items of page `page` (0-based) at the current page size. */
export function pageOf<T>(items: T[], page: number): T[] {
	if (!pager.size) return items;
	return items.slice(page * pager.size, (page + 1) * pager.size);
}
