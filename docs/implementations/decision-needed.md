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
- **If it must fully meet the license:** we recommend C. It's the cheapest, and publishes nothing that isn't already inside the binary. D and E only make sense if Bun itself becomes a problem. C comes in two ways ([below](#if-you-choose-c)).

## If you choose C

C doesn't change how anfra runs anfra-node: anfra keeps embedding the same single file. What it adds is a way for a user to build **their own** anfra-node, with their changed JavaScriptCore, and run it instead. That's what the LGPL asks: users get our compiled code "so that the user can modify the Library and then relink to produce a modified executable" (section 6a). A user would:

1. Rebuild Bun with their changed JavaScriptCore, from Bun's public source and steps.
2. Get anfra-node's compiled JavaScript, the one part they can't make themselves, since our source is private.
3. Build their own anfra-node from the two: `bun build anfra-node.js --compile`.
4. Tell anfra to run theirs instead of the embedded one: `ANFRA_NODE_BIN=/path/to/their-anfra-node`. Today a released anfra ignores `ANFRA_NODE_BIN` (only development builds use it); C includes the small change to honour it.

This is the usual way the LGPL works for a program with the library built in: the program we ship never changes, and a user links our compiled parts with their own library into a new one.

**Your choice is step 2: how users get the compiled code.**

| | **C1. Publish it** | **C2. Offer it on request** |
|---|---|---|
| What happens | Each anfra release includes anfra-node's compiled JavaScript, downloadable next to the binaries (section 6d: "from the same place") | The notices promise to send it to anyone who asks, "valid for at least three years" (section 6c) |
| Who gets the code | Anyone | Only those who ask |
| Upkeep | None: each release does it | Keep every release's code for 3+ years, and answer requests |
| Work | ~1–2 days | About the same, minus publishing, plus the archive and a request process |

We recommend **C1**, unless the business doesn't want the compiled code downloadable by anyone, in which case **C2**.

Either way, two more things:

- **Our terms.** Section 6 asks that the terms anfra-node ships under allow users to change it for their own use, and to reverse-engineer it to debug those changes. anfra is Apache-2.0, which allows both; anfra-node's source is closed. Please confirm the terms cover it, or we add that permission to anfra-node's notices.
- **The engineering work:** build anfra-node's compiled JavaScript as its own file first, then the binary from it, so the two match; one per platform, since anfra-node carries a platform-specific add-on (`@holistics/aml`); a CI check that it runs on a stock Bun of the same version; the rebuild note; the LGPL texts (option B, which C includes); and `ANFRA_NODE_BIN` in released anfra.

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
