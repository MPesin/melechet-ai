import { useTranslation } from "react-i18next";
import { OWNER } from "../lib/owner";
import { Icon, type IconName } from "./icons";

/** Contact links and copyright, at the end of every page and of the sign-in page. */
export function Footer() {
  const { t } = useTranslation();
  const links: { icon: IconName; href: string; label: string }[] = [
    { icon: "mail", href: `mailto:${OWNER.email}`, label: t("footer.email", { email: OWNER.email }) },
    { icon: "github", href: OWNER.github, label: t("footer.github") },
    { icon: "linkedin", href: OWNER.linkedin, label: t("footer.linkedin") },
    { icon: "globe", href: OWNER.website, label: t("footer.website", { site: new URL(OWNER.website).host }) },
  ];
  return (
    <footer className="site-footer">
      <ul className="site-footer-links" aria-label={t("footer.contact", { name: OWNER.name })}>
        {links.map((l) => (
          <li key={l.icon}>
            <a
              href={l.href}
              className="site-footer-link"
              aria-label={l.label}
              title={l.label}
              {...(l.href.startsWith("https:") ? { target: "_blank", rel: "noopener noreferrer" } : {})}
            >
              <Icon name={l.icon} />
            </a>
          </li>
        ))}
      </ul>
      <p>{t("footer.rights", { year: String(new Date().getFullYear()), name: OWNER.name })}</p>
    </footer>
  );
}
