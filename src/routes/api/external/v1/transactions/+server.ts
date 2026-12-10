import { apiEndpoint, parseQuery } from "$lib/server/external-api/http";
import {
  assertSortAllowed,
  listTransactionDtos,
  transactionsQuery,
} from "$lib/server/external-api/transactions";
import { publicOrigin } from "$lib/server/external-api/urls";

export const GET = apiEndpoint(
  "transactions:read",
  ({ userId, grant, url }) => {
    const query = parseQuery(url, transactionsQuery);
    assertSortAllowed(grant, query);
    return listTransactionDtos(userId, grant, query, publicOrigin(url));
  },
  "GET /transactions",
);
