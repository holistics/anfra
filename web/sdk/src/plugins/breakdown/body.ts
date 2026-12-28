// `breakdown`'s frame body: the popover's view, the button on the chart under the pointer and the tag
// on a changed one, built as its own script (`anfra-sdk:body/breakdown`), which a frame runs the
// first time a reader points at a chart they can break down.
import { tags } from './tag';
import { trigger } from './trigger';
import { view } from './view';

export default { view, tags, trigger };
