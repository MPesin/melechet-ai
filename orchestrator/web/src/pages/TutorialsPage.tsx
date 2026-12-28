import { useTranslation } from "react-i18next";
import { Link, useParams } from "react-router-dom";
import { Empty, ErrorNote, Loading, Prose } from "../components/ui";
import { useTutorials } from "../hooks/useTutorials";

/** The tutorials, in reading order. The text comes from the API. */
export function TutorialsPage() {
  const { t } = useTranslation(["tutorials", "common"]);
  const q = useTutorials();

  return (
    <div className="page">
      <div className="page-head">
        <h1>{t("title")}</h1>
      </div>
      <p className="muted section-hint">{t("intro", { app: t("common:app.name") })}</p>

      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={q.retry} />}

      <ol className="card-grid tutorial-list">
        {(q.list ?? []).map((tut, i) => (
          <li key={tut.id}>
            <Link to={`/tutorials/${tut.id}`} className="card card-link tutorial-card">
              <span className="tutorial-num" aria-hidden="true">
                {i + 1}
              </span>
              <h2>{tut.title}</h2>
              <p className="muted">{tut.summary}</p>
            </Link>
          </li>
        ))}
      </ol>
    </div>
  );
}

/** One tutorial, with links to the one before and the next. The sidebar lists them all. */
export function TutorialPage() {
  const { t: tr } = useTranslation(["tutorials", "common"]);
  const { id } = useParams();
  const q = useTutorials();
  const list = q.list ?? [];
  const at = list.findIndex((t) => t.id === id);
  const t = list[at];
  const prev = list[at - 1];
  const next = list[at + 1];

  return (
    <div className="page">
      <nav className="crumbs" aria-label={tr("common:nav.breadcrumb")}>
        <Link to="/tutorials">{tr("title")}</Link>
        <span aria-hidden="true">/</span>
        <span>{t?.title ?? tr("tutorial")}</span>
      </nav>

      {q.loading && <Loading />}
      {q.error && <ErrorNote message={q.error} onRetry={q.retry} />}
      {q.list && !t && (
        <Empty title={tr("notFound")}>
          <Link to="/tutorials">{tr("all")}</Link>
        </Empty>
      )}

      {t && (
        <article className="tutorial">
          <h1>{t.title}</h1>
          <Prose text={t.body} className="tutorial-body" headingIds />
          <nav className="tutorial-steps" aria-label={tr("more")}>
            {prev ? (
              <Link to={`/tutorials/${prev.id}`} className="btn">
                {tr("previous", { title: prev.title })}
              </Link>
            ) : (
              <span />
            )}
            {next ? (
              <Link to={`/tutorials/${next.id}`} className="btn btn-primary">
                {tr("next", { title: next.title })}
              </Link>
            ) : (
              <Link to="/tutorials" className="btn">
                {tr("all")}
              </Link>
            )}
          </nav>
        </article>
      )}
    </div>
  );
}
