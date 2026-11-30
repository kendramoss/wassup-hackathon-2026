// The business pages use the site's one top bar (site-bar.tsx): the
// technical sections in the business look, with no view toggle.
import { SiteBar } from "../site-bar";
import "./business.css";

export function BusinessBar() {
  return <SiteBar />;
}
