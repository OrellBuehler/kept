import { apiEndpoint, parseQuery } from "$lib/server/external-api/http";
import {
  listUpcomingPaymentDtos,
  upcomingQuery,
} from "$lib/server/external-api/payments";

export const GET = apiEndpoint(
  "forecast:read",
  ({ userId, grant, url }) =>
    listUpcomingPaymentDtos(userId, grant, parseQuery(url, upcomingQuery)),
  "GET /payments/upcoming",
);
