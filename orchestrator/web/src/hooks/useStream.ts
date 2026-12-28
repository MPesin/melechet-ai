import { useEffect, useRef } from "react";
import { subscribeStream, type StreamListener } from "../api/stream";

/**
 * Subscribe to live updates for a ticket, a project, or everything.
 * Pass `enabled = false` to stay disconnected (e.g. while an id is unknown).
 */
export function useStream(
  filter: { ticketId?: string; projectId?: string },
  listener: StreamListener,
  enabled = true,
) {
  const ref = useRef(listener);
  ref.current = listener;
  const { ticketId, projectId } = filter;

  useEffect(() => {
    if (!enabled) return;
    return subscribeStream(
      { ticketId, projectId },
      {
        onEvent: (ev) => ref.current.onEvent(ev),
        onReconnect: () => ref.current.onReconnect?.(),
      },
    );
  }, [ticketId, projectId, enabled]);
}
