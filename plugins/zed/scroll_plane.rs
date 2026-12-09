//! Lossless Kitty presentation for Rex. A scroll translates existing pixels.
//! Match complete bands at their new positions, then upload only uncovered rows.
//! The old frame stays visible throughout the potentially large uploads.
use std::sync::Arc;

use super::{FrameStats, Framebuffer, Layout, Rect};
use crate::term::kitty::{At, KittyEncoder, Placement, delete_image, present_band, remove_band};

const BAND_HEIGHT: usize = 128;
const MIN_MOVING_HEIGHT: usize = 32;
const FIRST_IMAGE: u32 = 0x100000;

#[derive(Clone)]
struct Band {
    image: u32,
    placement: u32,
    y: usize,
    rows: usize,
    rgb: Arc<[u8]>,
    // A non-uniform part of a row quickly rejects unrelated positions. Always
    // compare the entire band before reusing it, including its background.
    anchor: Option<usize>,
}

impl Band {
    fn new(image: u32, y: usize, stride: usize, pixels: &[u8]) -> Self {
        let anchor = pixels
            .chunks_exact(stride)
            .enumerate()
            .find_map(|(row, line)| {
                line.chunks_exact(3)
                    .position(|p| p != &line[..3])
                    .map(|x| row * stride + x * 3)
            });
        Self {
            image,
            placement: 1,
            y,
            rows: pixels.len() / stride,
            rgb: pixels.into(),
            anchor,
        }
    }

    fn matches(&self, y: usize, rgb: &[u8], stride: usize, occupied: &[bool]) -> bool {
        let end = y + self.rows;
        if end > occupied.len() || occupied[y..end].contains(&true) {
            return false;
        }
        let target = &rgb[y * stride..end * stride];
        if let Some(at) = self.anchor {
            let to = (at + 12).min(target.len());
            if self.rgb[at..to] != target[at..to] {
                return false;
            }
        }
        self.rgb.as_ref() == target
    }
}

#[derive(Clone)]
struct Frame {
    columns: Vec<Vec<Band>>,
    free: Vec<u32>,
    next: u32,
}

impl Default for Frame {
    fn default() -> Self {
        Self {
            columns: Vec::new(),
            free: Vec::new(),
            next: FIRST_IMAGE,
        }
    }
}

impl Frame {
    fn allocate(&mut self) -> u32 {
        self.free.pop().unwrap_or_else(|| {
            let id = self.next;
            self.next += 1;
            id
        })
    }
}

#[derive(Default)]
pub(super) struct Plane {
    shown: Frame,
    pending: Option<Frame>,
    pub(super) invalid: bool,
    pub(super) repair: bool,
    last_shift: isize,
    scratch: Vec<u8>,
}

// Kitty positions are a cell plus a pixel offset within it. A band can move a
// fraction of a cell when Zed’s font and Rex’s terminal font have different sizes.
fn position(layout: &Layout, x: u32, y: usize) -> At {
    let y = y as u32;
    At {
        col: layout.origin_col + (x / layout.cell_w) as u16,
        row: layout.origin_row + (y / layout.cell_h) as u16,
        x: x % layout.cell_w,
        y: y % layout.cell_h,
    }
}

impl Plane {
    pub(super) fn compose(
        &mut self,
        source: &Framebuffer,
        layout: &Layout,
        column_width: u32,
        dirty: &[bool],
        encoder: &mut KittyEncoder,
        out: &mut Vec<u8>,
    ) -> FrameStats {
        let start = out.len();
        let mut stats = FrameStats::default();
        let mut show = Vec::new();
        let mut remove = Vec::new();
        let mut retired = Vec::new();
        // Only Arc handles are cloned here. Retrying after a full writer queue
        // always starts from the last frame actually submitted to the terminal.
        let mut next = self.shown.clone();
        next.columns.resize_with(dirty.len(), Vec::new);
        if self.invalid {
            for band in self.shown.columns.iter().flatten() {
                delete_image(&mut remove, band.image);
                retired.push(band.image);
            }
            for column in &mut next.columns {
                column.clear();
            }
        }
        let (ox, oy) = if layout.needs_scaling() {
            (0, 0)
        } else {
            (layout.src.x, layout.src.y)
        };
        for (column, &changed) in dirty.iter().enumerate() {
            if !(changed || self.invalid || self.repair) {
                continue;
            }
            let x = column as u32 * column_width;
            let width = column_width.min(layout.dst_w - x);
            let stride = width as usize * 3;
            let height = layout.dst_h as usize;
            self.scratch.resize(stride * height, 0);
            source.pack_rgb_into(
                Rect::new(ox + x, oy, width, layout.dst_h),
                &mut self.scratch,
            );
            let old = std::mem::take(&mut next.columns[column]);
            let mut claims = vec![false; height];
            let mut bands = Vec::new();
            let mut moving = Vec::new();
            // Fixed toolbars, sidebars and undamaged editor bands have priority.
            for band in old {
                if band.matches(band.y, &self.scratch, stride, &claims) {
                    claims[band.y..band.y + band.rows].fill(true);
                    if self.repair {
                        let mut repaired = band;
                        remove_band(&mut remove, repaired.image, repaired.placement);
                        repaired.placement = 3 - repaired.placement;
                        present_band(
                            &mut show,
                            repaired.image,
                            repaired.placement,
                            position(layout, x, repaired.y),
                        );
                        bands.push(repaired);
                    } else {
                        bands.push(band);
                    }
                } else {
                    moving.push(band);
                }
            }
            for mut band in moving {
                let guess = band.y.checked_add_signed(self.last_shift);
                let fits = |y| band.matches(y, &self.scratch, stride, &claims);
                let dest = guess.filter(|&y| fits(y)).or_else(|| {
                    // Bound fragmentation and avoid scanning flat, ambiguous backgrounds.
                    if band.rows < MIN_MOVING_HEIGHT || band.anchor.is_none() {
                        return None;
                    }
                    (0..=height - band.rows).find(|&y| fits(y))
                });
                if let Some(y) = dest {
                    self.last_shift = y as isize - band.y as isize;
                    claims[y..y + band.rows].fill(true);
                    remove_band(&mut remove, band.image, band.placement);
                    band.y = y;
                    band.placement = 3 - band.placement;
                    present_band(
                        &mut show,
                        band.image,
                        band.placement,
                        position(layout, x, y),
                    );
                    bands.push(band);
                } else {
                    delete_image(&mut remove, band.image);
                    retired.push(band.image);
                }
            }
            // Split each uncovered run evenly so repeated scrolling does not
            // leave a growing sequence of one-row textures at the viewport edge.
            let mut y = 0;
            while y < height {
                if claims[y] {
                    y += 1;
                    continue;
                }
                let end = y + claims[y..].iter().position(|&v| v).unwrap_or(height - y);
                while y < end {
                    let remaining = end - y;
                    let rows = remaining.div_ceil(remaining.div_ceil(BAND_HEIGHT));
                    let rgb = &self.scratch[y * stride..(y + rows) * stride];
                    let band = Band::new(next.allocate(), y, stride, rgb);
                    let target = Placement {
                        id: band.image,
                        col: 0,
                        row: 0,
                        w: width,
                        h: rows as u32,
                    };
                    encoder.upload_rgb(out, target, rgb);
                    present_band(
                        &mut show,
                        band.image,
                        band.placement,
                        position(layout, x, y),
                    );
                    bands.push(band);
                    stats.tiles += 1;
                    stats.pixels += u64::from(width) * rows as u64;
                    y += rows;
                }
            }
            bands.sort_unstable_by_key(|b| b.y);
            next.columns[column] = bands;
        }
        // No visible placement is retired until every replacement is available.
        out.extend_from_slice(&show);
        out.extend_from_slice(&remove);
        next.free.extend(retired);
        self.pending = Some(next);
        stats.bytes = out.len() - start;
        stats
    }

    pub(super) fn discard(&mut self) {
        self.pending = None;
    }

    pub(super) fn commit(&mut self) {
        if let Some(frame) = self.pending.take() {
            self.shown = frame;
            self.invalid = false;
            self.repair = false;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::cli::ScaleMode;
    use crate::term::Metrics;

    // Each scanline has a unique stripe. The stationary header, footer and
    // sidebar catch accidental movement outside the scrolled editor region.
    fn desktop(shift: usize) -> (Layout, Framebuffer) {
        let metrics = Metrics {
            cols: 12,
            rows: 51,
            px_w: 120,
            px_h: 663,
            cell_w: 10,
            cell_h: 13,
        };
        let (width, height) = metrics.image_area();
        let layout = Layout::compute(&metrics, ScaleMode::Native, width, height, (0, 0));
        let mut pixels = Vec::new();
        for y in 0..height as usize {
            for x in 0..width as usize {
                let line = if x < 60 && (30..620).contains(&y) {
                    y + shift
                } else {
                    y
                };
                pixels.extend_from_slice(&[(line >> 8) as u8, line as u8, x as u8]);
            }
        }
        let mut fb = Framebuffer::new(width, height);
        fb.apply_rgb(Rect::new(0, 0, width, height), &pixels)
            .unwrap();
        (layout, fb)
    }

    fn check_frame(frame: &Frame, fb: &Framebuffer) {
        let mut ids = std::collections::HashSet::new();
        for (column, bands) in frame.columns.iter().enumerate() {
            let mut y = 0;
            for band in bands {
                assert_eq!(band.y, y, "gap or overlapping placement");
                assert!(ids.insert(band.image));
                let mut expected = Vec::new();
                fb.pack_rgb(
                    Rect::new(column as u32 * 60, y as u32, 60, band.rows as u32),
                    &mut expected,
                );
                assert_eq!(band.rgb.as_ref(), expected);
                y += band.rows;
            }
            assert_eq!(y, fb.height() as usize);
        }
        assert!(frame.free.iter().all(|id| !ids.contains(id)));
    }

    #[test]
    fn scroll_reuses_pixels_and_keeps_the_old_frame_until_commit() {
        let mut plane = Plane::default();
        let mut encoder = KittyEncoder::new(false);
        let (layout, first) = desktop(0);
        let mut out = Vec::new();
        let whole = plane.compose(&first, &layout, 60, &[true; 2], &mut encoder, &mut out);
        plane.commit();
        check_frame(&plane.shown, &first);

        for shift in [29, 58, 0, 700, 700, 73] {
            let (_, next) = desktop(shift);
            out.clear();
            let stats = plane.compose(&next, &layout, 60, &[true, false], &mut encoder, &mut out);
            if shift == 29 {
                assert!(stats.pixels < whole.pixels / 2);
                let commands = String::from_utf8_lossy(&out);
                assert!(commands.rfind("a=t,").unwrap() < commands.find("a=p,").unwrap());
                assert!(commands.rfind("a=p,").unwrap() < commands.find("a=d,").unwrap());
                // Discard this proposal and retry from the bytes the terminal actually holds.
                plane.discard();
                check_frame(&plane.shown, &first);
                let mut retry = Vec::new();
                plane.compose(&next, &layout, 60, &[true, false], &mut encoder, &mut retry);
                assert_eq!(out, retry);
            }
            plane.commit();
            check_frame(&plane.shown, &next);
        }
        let (_, same) = desktop(73);
        out.clear();
        plane.compose(&same, &layout, 60, &[true; 2], &mut encoder, &mut out);
        assert!(out.is_empty(), "unchanged pixels generated a Kitty command");
        plane.repair = true;
        plane.compose(&same, &layout, 60, &[true; 2], &mut encoder, &mut out);
        let wire = String::from_utf8(out).unwrap();
        assert!(!wire.contains("a=t,"));
        assert!(wire.contains("a=p,"));
    }
}
