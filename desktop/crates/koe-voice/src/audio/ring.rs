//! `core:voice` `audio/PcmRingBuffer`.

/// Circular buffer of the last `capacity` samples: the pre-roll that is prepended to an utterance, because the VAD
/// reports speech start a few windows after the voice really begins.
#[derive(Clone, Debug)]
pub struct PcmRingBuffer {
    data: Vec<i16>,
    write_pos: usize,
    size: usize,
}

impl PcmRingBuffer {
    pub fn new(capacity: usize) -> Self {
        Self {
            data: vec![0; capacity],
            write_pos: 0,
            size: 0,
        }
    }

    pub fn capacity(&self) -> usize {
        self.data.len()
    }

    /// Samples held, at most [`PcmRingBuffer::capacity`].
    pub fn len(&self) -> usize {
        self.size
    }

    pub fn is_empty(&self) -> bool {
        self.size == 0
    }

    pub fn write(&mut self, samples: &[i16]) {
        let capacity = self.capacity();
        if capacity == 0 {
            return;
        }
        // Only the tail survives.
        let samples = &samples[samples.len().saturating_sub(capacity)..];
        let count = samples.len();
        let first = count.min(capacity - self.write_pos);
        self.data[self.write_pos..self.write_pos + first].copy_from_slice(&samples[..first]);
        self.data[..count - first].copy_from_slice(&samples[first..]);
        self.write_pos = (self.write_pos + count) % capacity;
        self.size = capacity.min(self.size + count);
    }

    /// Oldest to newest.
    pub fn snapshot(&self) -> Vec<i16> {
        // Also a capacity of 0 (no pre-roll).
        if self.size == 0 {
            return Vec::new();
        }
        let capacity = self.capacity();
        let start = (self.write_pos + capacity - self.size) % capacity;
        let first = self.size.min(capacity - start);
        let mut out = Vec::with_capacity(self.size);
        out.extend_from_slice(&self.data[start..start + first]);
        out.extend_from_slice(&self.data[..self.size - first]);
        out
    }

    pub fn clear(&mut self) {
        self.write_pos = 0;
        self.size = 0;
    }
}
