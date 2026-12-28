import { useCallback, useEffect, useRef, useState, type DependencyList } from "react";
import { errorMessage } from "../api/client";

export type Query<T> = {
  data: T | undefined;
  /** Message from the last failed load; cleared by the next success. */
  error: string | undefined;
  /** True only for the first load of the current deps (refetches keep showing data). */
  loading: boolean;
  refetch: () => Promise<void>;
  /** Replace the data locally, e.g. with the body returned by a mutation. */
  setData: (next: T | ((prev: T | undefined) => T | undefined)) => void;
};

type State<T> = { data: T | undefined; error: string | undefined; loading: boolean };

/**
 * Minimal fetch-on-mount hook. Refetching keeps the previous data on screen,
 * and responses that arrive out of order are discarded.
 */
export function useQuery<T>(fn: () => Promise<T>, deps: DependencyList): Query<T> {
  const [state, setState] = useState<State<T>>({ data: undefined, error: undefined, loading: true });
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const seq = useRef(0);

  const refetch = useCallback(async () => {
    const n = ++seq.current;
    try {
      const data = await fnRef.current();
      if (n === seq.current) setState({ data, error: undefined, loading: false });
    } catch (e) {
      if (n === seq.current) setState((s) => ({ data: s.data, error: errorMessage(e), loading: false }));
    }
  }, []);

  useEffect(() => {
    setState({ data: undefined, error: undefined, loading: true });
    void refetch();
    return () => {
      seq.current++; // drop any response still in flight
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, deps);

  const setData = useCallback<Query<T>["setData"]>((next) => {
    seq.current++; // a mutation result is newer than any fetch in flight
    setState((s) => ({
      data: typeof next === "function" ? (next as (prev: T | undefined) => T | undefined)(s.data) : next,
      error: undefined,
      loading: false,
    }));
  }, []);

  return { ...state, refetch, setData };
}
