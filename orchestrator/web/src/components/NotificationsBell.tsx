import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router-dom";
import { api } from "../api/client";
import type { Notification } from "../api/types";
import { useQuery } from "../hooks/useQuery";
import { useStream } from "../hooks/useStream";
import { useAction, useDebounced, useDismiss } from "../hooks/util";
import { enablePush, pushEnabled, pushSupported } from "../lib/push";
import { Empty, ErrorNote, Loading, RelTime } from "./ui";
import { Icon } from "./icons";

function sortNewestFirst(list: Notification[]): Notification[] {
  return [...list].sort((a, b) => b.created_at.localeCompare(a.created_at));
}

/** A notification's url as a route of this app, or undefined when it leads elsewhere. */
function localPath(url: string): string | undefined {
  try {
    const u = new URL(url, window.location.origin);
    return u.origin === window.location.origin ? u.pathname + u.search + u.hash : undefined;
  } catch {
    return undefined;
  }
}

export function NotificationsBell() {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  const navigate = useNavigate();
  const q = useQuery(() => api.listNotifications(), []);
  const refetch = useDebounced(() => void q.refetch(), 400);
  const act = useAction();

  useDismiss(wrap, open, () => setOpen(false));

  useStream(
    {},
    {
      onEvent: (ev) => {
        if (ev.kind !== "notification") return;
        const n = ev.notification;
        if (!n) {
          refetch();
          return;
        }
        q.setData((prev) => {
          const rest = (prev ?? []).filter((x) => x.id !== n.id);
          return [n, ...rest];
        });
      },
      onReconnect: refetch,
    },
  );

  const items = sortNewestFirst(q.data ?? []);
  const unread = items.filter((n) => !n.read).length;

  const markRead = (n: Notification) => {
    if (n.read) return;
    q.setData((prev) => prev?.map((x) => (x.id === n.id ? { ...x, read: true } : x)));
    void act.run(() => api.markNotificationRead(n.id)).then(() => {
      // On failure the refetch restores the unread state.
      refetch();
    });
  };

  const onPick = (n: Notification) => {
    markRead(n);
    if (n.ticket_id) {
      setOpen(false);
      navigate(`/tickets/${n.ticket_id}`);
      return;
    }
    const to = n.url ? localPath(n.url) : undefined;
    if (to) {
      setOpen(false);
      navigate(to);
    }
  };

  return (
    <div className="popover-wrap" ref={wrap}>
      <button
        type="button"
        className="icon-btn"
        aria-label={unread > 0 ? t("notifications.labelUnread", { count: unread }) : t("notifications.label")}
        aria-expanded={open}
        onClick={() => setOpen((o) => !o)}
      >
        <Icon name="bell" />
        {unread > 0 && <span className="count-pill">{unread > 99 ? "99+" : unread}</span>}
      </button>

      {open && (
        <div className="popover notif-panel" role="dialog" aria-label={t("notifications.label")}>
          <div className="popover-head">
            <strong>{t("notifications.label")}</strong>
            {unread > 0 && (
              <button
                type="button"
                className="btn btn-small btn-ghost"
                onClick={() => items.filter((n) => !n.read).forEach(markRead)}
              >
                {t("notifications.markAllRead")}
              </button>
            )}
          </div>
          {act.error && <ErrorNote message={act.error} />}
          <div className="notif-list">
            {q.loading && <Loading />}
            {q.error && !q.data && <ErrorNote message={q.error} onRetry={() => void q.refetch()} />}
            {q.data && items.length === 0 && (
              <Empty title={t("notifications.emptyTitle")}>{t("notifications.emptyHint")}</Empty>
            )}
            {items.map((n) => (
              <button
                type="button"
                key={n.id}
                className={`notif${n.read ? "" : " notif-unread"}`}
                onClick={() => onPick(n)}
              >
                <span className="notif-title">
                  {!n.read && <span className="unread-dot" aria-label={t("notifications.unread")} />}
                  {n.title}
                </span>
                {n.body && <span className="notif-body">{n.body}</span>}
                <span className="notif-meta">
                  <RelTime ts={n.created_at} />
                  {n.ticket_id ? <span> · {t("notifications.openTicket")}</span> : n.url && localPath(n.url) ? <span> · {t("notifications.open")}</span> : null}
                </span>
              </button>
            ))}
          </div>
          <PushControl />
        </div>
      )}
    </div>
  );
}

/** "Enable notifications": hidden unless the server has a VAPID key and the browser supports push. */
function PushControl() {
  const { t } = useTranslation();
  const [key, setKey] = useState("");
  const [enabled, setEnabled] = useState(false);
  const act = useAction();

  useEffect(() => {
    if (!pushSupported()) return;
    let alive = true;
    api
      .getPushConfig()
      .then(async (cfg) => {
        const on = cfg.vapid_public_key ? await pushEnabled().catch(() => false) : false;
        if (!alive) return;
        setKey(cfg.vapid_public_key);
        setEnabled(on);
      })
      .catch(() => {
        /* push is optional: keep the control hidden */
      });
    return () => {
      alive = false;
    };
  }, []);

  if (!key) return null;

  return (
    <div className="popover-foot">
      {enabled ? (
        <span className="muted">{t("notifications.push.on")}</span>
      ) : (
        <button
          type="button"
          className="btn btn-small"
          disabled={act.busy}
          onClick={() =>
            void act.run(async () => {
              await enablePush(key);
              setEnabled(true);
            })
          }
        >
          {act.busy ? t("notifications.push.enabling") : t("notifications.push.enable")}
        </button>
      )}
      {act.error && <ErrorNote message={act.error} />}
    </div>
  );
}
