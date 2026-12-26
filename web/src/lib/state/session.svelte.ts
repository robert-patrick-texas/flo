/** Who is signed in, and what flo says about itself. The root layout starts it before any page is shown. */
import { answer, api, ApiProblem, setCsrfToken, type Schema } from '../api/client.ts';
import { setZone } from '../time.ts';
import { forgetNames } from './names.svelte.ts';
import { belongTo, forget } from './own.ts';

type Role = Schema['AccountRole'];
const RANK: Record<Role, number> = { 'read-only': 0, operator: 1, admin: 2 };
/** The words for a role, for a sentence such as "Only operators and admins can do this." */
export const WHO: Record<Role, string> = {
	'read-only': 'people who are signed in',
	operator: 'operators and admins',
	admin: 'admins'
};

class Session {
	me = $state.raw<Schema['Me'] | null>(null);
	version = $state.raw<Schema['Version'] | null>(null);
	/** Why flo cannot start, when it is not that nobody is signed in. */
	trouble = $state.raw<ApiProblem | null>(null);
	ready = $state(false);

	/** Whether the person may do what needs this role. The API decides; this only hides a button. */
	may(role: Role): boolean {
		return this.me !== null && RANK[this.me.role] >= RANK[role];
	}

	async start(): Promise<void> {
		this.trouble = null;
		try {
			this.version ??= await answer(api.GET('/version'));
			setZone(this.version.time_zone);
			this.enter(await answer(api.GET('/session')));
		} catch (e) {
			if (!(e instanceof ApiProblem)) throw e;
			if (e.problem.status !== 401) this.trouble = e;
		}
		this.ready = true;
	}

	enter(me: Schema['Me']): void {
		if (belongTo(me.sign_in)) forgetNames();
		setCsrfToken(me.csrf_token);
		this.me = me;
	}

	/** The session ended on the server. */
	leave(): void {
		setCsrfToken('');
		this.me = null;
	}

	async signOut(): Promise<void> {
		try {
			await answer(api.DELETE('/session'));
		} catch (e) {
			// The session has already ended, and that is what the person wants.
			if (!(e instanceof ApiProblem) || e.problem.status !== 401) throw e;
		}
		forget();
		forgetNames();
		this.leave();
	}
}

export const session = new Session();
