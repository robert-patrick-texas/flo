/** A mistake that the page finds itself, in the form of one from the API, so that forms show both alike. */
import { ApiProblem } from '../api/client.ts';

export const apiProblem = (title: string, next: string): ApiProblem =>
	new ApiProblem({ code: 'not_possible', status: 422, title, next });
