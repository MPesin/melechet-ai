// Finds one order. The email address must match, so that nobody can look up
// somebody else's order by guessing its number.
import orders from "./orders.json" with { type: "json" };

const LABELS = { received: "We have your order", baking: "In the oven", ready: "Ready to collect" };

export function findOrder(number, email) {
  const order = orders.find((o) => o.number === Number(number) && o.email === email.trim().toLowerCase());
  return order ? { number: order.number, status: LABELS[order.status], collectAt: order.collectAt } : null;
}
