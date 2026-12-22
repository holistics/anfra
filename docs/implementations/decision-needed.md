# Decision needed: JavaScriptCore's LGPL in anfra-node

For Holistics' licensing owner. The rest of the [third-party notices](third-party-notices.md) work doesn't depend on this.

## The question

anfra-node contains two libraries under the LGPL. Today we meet two of the license's four conditions ([below](#the-problem)): we say the libraries are inside, and where their source is. We don't include the LGPL's text, and users can't rebuild anfra-node with their own version of the library.

**Is today's solution acceptable, or must anfra-node fully meet the license?**

**If today's solution is acceptable:** nothing to do. We'd still suggest adding the LGPL's text (B below): about 20 lines, and it closes one of the two gaps.

**If anfra-node must fully meet the license,** there are three ways:

| Way | What it is | Work |
|---|---|---|
| **C** (recommended) | Ship the LGPL's text, and publish anfra-node's compiled code with each release, so users can run it on a Bun they rebuilt with their own library | ~1 day |
| **D** | Ship the LGPL's text, and Bun as a separate file users can replace | Days |
| **E** | Stop using Bun, so no LGPL code is left | Weeks |

C is the cheapest, and publishes nothing that isn't already inside the binary. D and E only make sense if Bun itself becomes a problem. For C, we also need you to confirm that the terms anfra-node ships under allow users to change it for their own use, and to reverse-engineer it to debug those changes, as the LGPL asks. anfra is Apache-2.0, which allows both; anfra-node's source is closed.

All the options at once:

| Option | What it is | LGPL conditions met | Work |
|---|---|---|---|
| **A** | Today: ship Bun's license file | 1, 3 | None |
| **B** | A, plus the LGPL's own text | 1, 2, 3 | ~20 lines |
| **C** | B, plus publish anfra-node's compiled code | All | ~1 day |
| **D** | B, plus ship Bun as a separate, replaceable file | All | Days |
| **E** | Stop using Bun | No LGPL left | Weeks |

## The problem

anfra-node is built with `bun build --compile`, which attaches our JavaScript to a copy of the whole Bun program. So every anfra-node, inside every public anfra release, contains Bun's libraries, two of them under the LGPL:

- **JavaScriptCore**, the JavaScript engine that runs anfra-node's code: LGPL-2.0 or later.
- **tinycc**, a C compiler anfra-node never uses: LGPL-2.1. It's still in the binary, and a license applies to shipping code, not to running it.

The LGPL lets closed software ship such a library on four conditions ([LGPL-2.1](https://www.gnu.org/licenses/old-licenses/lgpl-2.1.html), section 6):

| # | Condition | Today |
|---|---|---|
| 1 | Say the library is used, and under the LGPL | Met: `anfra licenses` prints Bun's license file, which says so |
| 2 | Include the LGPL's text | **Not met:** Bun's license file names the LGPL, without its text |
| 3 | Give the library's source | Mostly met: Bun's license file points to its public repo; the exact version is named in Bun's build files |
| 4 | Let users rebuild the program with their own version of the library, and allow that in our terms | **Not met:** that needs anfra-node's compiled JavaScript, which we don't publish |

These conditions apply to us directly, not only to Bun: the LGPL binds whoever distributes the library, and we distribute it inside anfra.

## Why today's solution, for now

Option A, since 2026-12-17, as a known risk until you decide:

- **It's your call.** Accepting the risk, or publishing anfra-node's compiled code, is a licensing decision. A changes nothing we'd have to undo.
- **The risk is small in practice.** No enforcement against programs built with Bun is known.
- **Others do the same or less.** Bun's own download ships no license files, Bun gives no guidance for compiled programs, and the other Bun-compiled projects we found stop at notices.
- **Moving up is cheap.** B or C can ship within a release, if anyone asks. anfra itself needs no change for C: it can already use an anfra-node the user runs (`ANFRA_NODE_URL`).

## If today's solution stays

| What could happen | How likely | Cost |
|---|---|---|
| Nothing | Most likely | None |
| A user asks how to rebuild anfra-node | Low | We do C, under time pressure |
| A large customer's legal review flags it | Low, but growing as anfra sells to larger companies | A deal waits until we do C |
| A copyright holder objects | Very low | Under section 8, breaking the terms ends our right to ship the library automatically, with no grace period: in theory, no anfra-node, so no anfra, until they allow it again. In practice, a request to fix usually comes first |

This is the engineering team's reading, not legal advice.

## How others handle it

Checked on 2026-12-22:

- **Bun gives no answer** for programs made with `bun build --compile`. [Its license page](https://github.com/oven-sh/bun/blob/main/docs/project/license.mdx) only covers rebuilding Bun itself, and [an issue asking about this](https://github.com/oven-sh/bun/issues/25931) has had no reply since January 2026.
- **Other Bun-compiled projects range from A to B**, and none publishes its compiled code: [framejob](https://github.com/kpgalligan/framejob/issues/380) kept a notice only and plans to drop Bun; [house](https://github.com/carlesandres/house/issues/451) ships the LGPL text and rebuild steps; [remi](https://github.com/yooz-labs/remi/issues/1256) hasn't decided.
- **For LGPL libraries in closed programs in general,** the usual routes are a separate, replaceable file (Chrome and Electron ship FFmpeg that way: our D); giving users compiled parts to relink, allowed but rarely done (our C); a commercial license, which WebKit doesn't offer; or a runtime under a permissive license, as Deno and Node.js use (our E).
