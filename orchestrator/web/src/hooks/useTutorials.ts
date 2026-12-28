import { api } from "../api/client";
import { useQuery } from "./useQuery";

type Tutorials = Awaited<ReturnType<typeof api.listTutorials>>;

// The tutorials ship with the app, so one load serves the whole visit: the
// sidebar and the page share it, and moving between tutorials shows no gap.
let known: Tutorials | undefined;
let loading: Promise<Tutorials> | undefined;

function load(): Promise<Tutorials> {
  if (known) return Promise.resolve(known);
  loading ??= api
    .listTutorials()
    .then((list) => (known = list))
    .finally(() => (loading = undefined));
  return loading;
}

/** Every tutorial, in reading order. */
export function useTutorials() {
  const q = useQuery(load, []);
  const data = q.data ?? known;
  return { list: data, loading: q.loading && !data, error: q.error, retry: () => void q.refetch() };
}
