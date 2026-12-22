# Decision needed: JavaScriptCore's LGPL in anfra-node

For Holistics' licensing owner. The rest of the [third-party notices](third-party-notices.md) work doesn't depend on this.

## The problem

anfra-node is built with `bun build --compile`, which attaches our JavaScript to a copy of the whole Bun program. So every anfra-node, inside every public anfra release, contains Bun's libraries, two of them under the LGPL:

- **JavaScriptCore**, the JavaScript engine that runs anfra-node's code: LGPL-2.0 or later.
- **tinycc**, a C compiler anfra-node never uses: LGPL-2.1. It's still in the binary, and a license applies to shipping code, not to running it.

The LGPL lets closed software ship such a library on four conditions ([LGPL-2.1](https://www.gnu.org/licenses/old-licenses/lgpl-2.1.html), section 6). They apply to us directly, not only to Bun: the LGPL binds whoever distributes the library.

| # | Condition | Today |
|---|---|---|
| 1 | Say the library is used, and under the LGPL | Met: `anfra licenses` prints Bun's license file, which says so |
| 2 | Include the LGPL's text | **Not met:** Bun's license file names the LGPL, without its text |
| 3 | Give the library's source | Mostly met: Bun's license file points to its public repo |
| 4 | Let users rebuild the program with their own version of the library, and allow that in our terms | **Not met:** that needs anfra-node's compiled JavaScript, which we don't publish |

The engineering team chose this, shipping Bun's license file only, on 2026-12-17, as a known risk until you decide: the choice is a licensing one, no enforcement against programs built with Bun is known, others do the same ([below](#how-others-handle-it)), and moving up later is cheap.

## The question

**Is today's solution acceptable, or must anfra-node fully meet the license?**

| Option | What it is | Conditions met | Work |
|---|---|---|---|
| **A** | Today's solution | 1, 3 | None |
| **B** | A, plus the LGPL's text | 1, 2, 3 | ~20 lines |
| **C** | B, plus publish anfra-node's compiled code with each release, so users can run it on a Bun they rebuilt with their own library | All | ~1 day |
| **D** | B, plus ship Bun as a separate file users can replace | All | Days |
| **E** | Stop using Bun, so no LGPL code is left | — | Weeks |

- **If today's solution is acceptable:** A. We'd still suggest B, which closes one of the two gaps for about 20 lines.
- **If it must fully meet the license:** we recommend C. It's the cheapest, and publishes nothing that isn't already inside the binary; anfra needs no change, since it can already use an anfra-node the user runs (`ANFRA_NODE_URL`). D and E only make sense if Bun itself becomes a problem. For C, we also need you to confirm that the terms anfra-node ships under allow users to change it for their own use, and to reverse-engineer it to debug those changes. anfra is Apache-2.0, which allows both; anfra-node's source is closed.

## If today's solution stays

| What could happen | How likely | Cost |
|---|---|---|
| Nothing | Most likely | None |
| A user asks how to rebuild anfra-node | Low | We do C, under time pressure |
| A large customer's legal review flags it | Low, but growing as anfra sells to larger companies | A deal waits until we do C |
| A copyright holder objects | Very low | Breaking the terms ends our right to ship the library automatically (section 8), with no grace period: in theory, no anfra-node, so no anfra. In practice, a request to fix usually comes first |

This is the engineering team's reading, not legal advice.

## How others handle it

Checked on 2026-12-22:

- **Bun gives no answer** for compiled programs: [its license page](https://github.com/oven-sh/bun/blob/main/docs/project/license.mdx) only covers rebuilding Bun itself, and [an issue asking](https://github.com/oven-sh/bun/issues/25931) has had no reply since January 2026. Bun's own download ships no license files.
- **Other Bun-compiled projects stop at A or B:** [framejob](https://github.com/kpgalligan/framejob/issues/380) kept a notice and plans to drop Bun; [house](https://github.com/carlesandres/house/issues/451) adds the LGPL text and rebuild steps; [remi](https://github.com/yooz-labs/remi/issues/1256) hasn't decided. None publishes its compiled code.
- **For LGPL libraries in closed programs in general:** a separate, replaceable file, as Chrome ships FFmpeg (our D); compiled parts for users to relink, allowed but rarely done (our C); or a runtime under a permissive license, as Deno and Node.js use (our E).
