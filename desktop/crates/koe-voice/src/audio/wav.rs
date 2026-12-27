//! Minimal RIFF/WAVE reader and writer for PCM 16-bit (`core:voice` `audio/Wav`). Stereo is downmixed to mono; any
//! other encoding is rejected (the test battery is 16 kHz mono).

use std::fmt;
use std::path::Path;

use super::pcm;

/// Why a WAV could not be read.
#[derive(Debug)]
pub enum WavError {
    /// The file could not be read.
    Io(std::io::Error),
    /// It is not a WAV the pipeline takes (Kotlin's `WavFormatException`).
    Format(String),
}

impl fmt::Display for WavError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            WavError::Io(e) => write!(f, "{e}"),
            WavError::Format(message) => f.write_str(message),
        }
    }
}

impl std::error::Error for WavError {}

impl From<std::io::Error> for WavError {
    fn from(e: std::io::Error) -> Self {
        WavError::Io(e)
    }
}

/// A WAV's audio, always mono after reading.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct WavData {
    pub sample_rate: u32,
    pub channels: u16,
    pub samples: Vec<i16>,
}

impl WavData {
    pub fn duration_ms(&self) -> i64 {
        if self.sample_rate == 0 {
            return 0;
        }
        self.samples.len() as i64 * 1000 / self.sample_rate as i64
    }
}

fn u16_at(bytes: &[u8], at: usize) -> u16 {
    u16::from_le_bytes([bytes[at], bytes[at + 1]])
}

fn i16_at(bytes: &[u8], at: usize) -> i16 {
    i16::from_le_bytes([bytes[at], bytes[at + 1]])
}

fn u32_at(bytes: &[u8], at: usize) -> u32 {
    u32::from_le_bytes([bytes[at], bytes[at + 1], bytes[at + 2], bytes[at + 3]])
}

/// Reads the WAV file at `path`.
pub fn read_file(path: &Path) -> Result<WavData, WavError> {
    read(&std::fs::read(path)?)
}

/// Reads a WAV from its bytes.
pub fn read(bytes: &[u8]) -> Result<WavData, WavError> {
    let format_error = |m: String| Err(WavError::Format(m));
    if bytes.len() < 12 || &bytes[0..4] != b"RIFF" || &bytes[8..12] != b"WAVE" {
        return format_error("not a RIFF/WAVE file".into());
    }
    let mut pos = 12usize;
    let mut format: i32 = -1;
    let mut channels: u16 = 0;
    let mut rate: u32 = 0;
    let mut bits: u16 = 0;
    while pos + 8 <= bytes.len() {
        let id = &bytes[pos..pos + 4];
        let size = u32_at(bytes, pos + 4) as usize;
        let body = pos + 8;
        match id {
            b"fmt " => {
                if body + 16 > bytes.len() {
                    return format_error("truncated fmt chunk".into());
                }
                format = u16_at(bytes, body) as i32;
                channels = u16_at(bytes, body + 2);
                rate = u32_at(bytes, body + 4);
                bits = u16_at(bytes, body + 14);
                // WAVE_FORMAT_EXTENSIBLE: the real format is the first 2 bytes of the sub-format GUID.
                if format == 0xFFFE && size >= 26 && body + 26 <= bytes.len() {
                    format = u16_at(bytes, body + 24) as i32;
                }
            }
            b"data" => {
                if format != 1 || bits != 16 {
                    return format_error(format!("need PCM 16-bit (format={format} bits={bits})"));
                }
                if !(1..=2).contains(&channels) {
                    return format_error(format!("need mono or stereo (channels={channels})"));
                }
                // Some writers put 0 or 0xFFFFFFFF in a streamed data chunk: read to the end of the file.
                let available = bytes.len() - body;
                let length = if size == 0 || size > available {
                    available
                } else {
                    size
                };
                let channels_usize = channels as usize;
                let frames = length / (2 * channels_usize);
                let samples = (0..frames)
                    .map(|i| {
                        if channels == 1 {
                            i16_at(bytes, body + i * 2)
                        } else {
                            let left = i16_at(bytes, body + i * 4) as i32;
                            let right = i16_at(bytes, body + i * 4 + 2) as i32;
                            ((left + right) / 2) as i16
                        }
                    })
                    .collect();
                return Ok(WavData {
                    sample_rate: rate,
                    channels: 1,
                    samples,
                });
            }
            _ => {}
        }
        // Chunks are word-aligned.
        pos = body.saturating_add(size).saturating_add(size & 1);
    }
    format_error("no data chunk".into())
}

/// Writes `samples` as a mono PCM 16-bit WAV at `path`, creating its folder.
pub fn write_file(path: &Path, samples: &[i16], sample_rate: u32) -> std::io::Result<()> {
    if let Some(parent) = path.parent() {
        std::fs::create_dir_all(parent)?;
    }
    std::fs::write(path, encode(samples, sample_rate))
}

/// `samples` as the bytes of a mono PCM 16-bit WAV.
pub fn encode(samples: &[i16], sample_rate: u32) -> Vec<u8> {
    let data_size = (samples.len() * 2) as u32;
    let mut out = Vec::with_capacity(44 + samples.len() * 2);
    out.extend_from_slice(b"RIFF");
    out.extend_from_slice(&(36 + data_size).to_le_bytes());
    out.extend_from_slice(b"WAVE");
    out.extend_from_slice(b"fmt ");
    out.extend_from_slice(&16u32.to_le_bytes());
    out.extend_from_slice(&1u16.to_le_bytes());
    out.extend_from_slice(&1u16.to_le_bytes());
    out.extend_from_slice(&sample_rate.to_le_bytes());
    out.extend_from_slice(&(sample_rate * 2).to_le_bytes());
    out.extend_from_slice(&2u16.to_le_bytes());
    out.extend_from_slice(&16u16.to_le_bytes());
    out.extend_from_slice(b"data");
    out.extend_from_slice(&data_size.to_le_bytes());
    out.extend_from_slice(&pcm::to_little_endian(samples));
    out
}
