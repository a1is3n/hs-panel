export type Role = 'admin' | 'viewer';

export interface User {
	username: string;
	display_name: string;
	role: Role;
}

export interface SessionInfo {
	user: User;
	csrf_token: string;
	expires_at: string;
}

/** Current login state, shared by the whole app. */
export const session = $state<{ checked: boolean; info: SessionInfo | null }>({
	checked: false,
	info: null
});

export function setSession(info: SessionInfo | null) {
	session.info = info;
	session.checked = true;
}

export const isAdmin = () => session.info?.user.role === 'admin';
