/**
 * The panels that have a ?, by the route. The page needs only this list before somebody opens a ?, and the texts stay where they are.
 * help.test.ts holds it to pages/ and says what is missing here.
 */
import { fits } from './texts.ts';

const SANKEY = 'Who talks to what';
const NETWORKS = 'Networks by application';
const WAYS = ['Ways', 'Site by gateway'];
export const ABOUT: Readonly<Record<string, readonly string[]>> = {
	'/admin/first-week': ['New routers'],
	'/enterprise-servers': ['Servers'],
	'/explore': [SANKEY, NETWORKS, ...WAYS],
	'/explore/address': WAYS,
	'/explore/compare': ['Two periods'],
	'/explore/heatmap': [NETWORKS],
	'/explore/sankey': [SANKEY, 'The data center on the way'],
	'/hosts': WAYS,
	'/hosts/[address]': WAYS,
	'/insight/capacity': ['Circuits against their rate', 'When it will be full', 'Is this usual?'],
	'/insight/internet': [...WAYS, 'Both sides of the firewall'],
	'/insight/path': ['The way each direction took', 'The way by each gateway'],
	'/insight/relationships': ['From <site> to <site>', 'Who talks to whom', 'Host pairs'],
	'/insight/security': ['Contacts', 'Hosts that contact many others'],
	'/insight/tunnels': ['VPN and partners'],
	'/interfaces/[id]': ['Counters and flows'],
	'/quality': ['Coverage', 'In against out', 'Counted once', 'Four times of a flow']
};
export const hasAbout = (route: string | null, title: string): boolean =>
	(ABOUT[route ?? ''] ?? []).some((t) => fits(t, title));
