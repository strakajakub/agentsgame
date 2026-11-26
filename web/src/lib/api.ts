export class ApiError extends Error {
	constructor(
		public code: string,
		public status: number,
		public detail?: string
	) {
		super(code);
	}
}

export async function api<T = any>(path: string, body?: unknown, method?: string): Promise<T> {
	const res = await fetch('/api' + path, {
		method: method ?? (body === undefined ? 'GET' : 'POST'),
		headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
		body: body === undefined ? undefined : JSON.stringify(body),
		credentials: 'same-origin'
	});
	const data = await res.json().catch(() => ({}));
	if (!res.ok) throw new ApiError(data.error ?? 'error', res.status, data.detail);
	return data as T;
}
