//! The models of the voice, pinned: where each one is downloaded from, its archive's size and SHA-256, and
//! the size and SHA-256 of each file it installs, with its license and attribution. Every model is a file of
//! `sherpa-onnx` (its releases `asr-models`, `tts-models`, `speaker-recongition-models`, or its export on Hugging
//! Face), and is downloaded from our copy of it, [`MODELS_BASE_URL`]`<SHA-256>/<file name>`: a path that always names
//! the same bytes, so a file the origin replaces never leaves a new install without its model.
//!
//! Only what is redistributable without a non-commercial or research-only clause gets in.

/// Where the models are downloaded from: [`ModelArchive::url`] is this, the download's SHA-256, `/` and its name.
/// Nothing falls back to another origin.
pub const MODELS_BASE_URL: &str = "https://get.koecode.ai/models/";

/// One file of an installed model: a model is installed when every file has its pinned size.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct ModelFile {
    /// Path inside the model's folder.
    pub name: &'static str,
    pub size: u64,
    pub sha256: &'static str,
}

/// The license of a third-party piece, as the Licenses view shows it.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct License {
    /// SPDX identifier.
    pub spdx: &'static str,
    /// The attribution text that goes with it.
    pub attribution: &'static str,
    /// Where the license was read (a model card, a LICENSE file).
    pub source: &'static str,
}

/// How a model is published.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Packing {
    /// A `.tar.bz2` with a folder of files.
    TarBz2,
    /// The model's only file, as it is ([`ModelArchive::files`] has just that one, with the download's pins).
    File,
}

/// A model downloaded on demand, installed into [`ModelArchive::dir_name`]: a `.tar.bz2` that unpacks into it, or
/// a single file put into it.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct ModelArchive {
    pub id: &'static str,
    pub url: &'static str,
    pub sha256: &'static str,
    pub size: u64,
    /// The folder the archive unpacks into, and the model's folder once installed.
    pub dir_name: &'static str,
    /// The files the app uses; the archive may carry more, which are not checked.
    pub files: &'static [ModelFile],
    pub packing: Packing,
    /// Whether it carries the `espeak-ng-data` the TTS phonemizes with ([`ESPEAK_NG_DATA_FILES`]).
    pub espeak_ng_data: bool,
    pub license: License,
}

impl ModelArchive {
    /// Every file the app uses: [`ModelArchive::files`], plus [`ESPEAK_NG_DATA_FILES`] for a voice.
    pub fn all_files(&self) -> impl Iterator<Item = &'static ModelFile> {
        let espeak: &'static [ModelFile] = if self.espeak_ng_data {
            ESPEAK_NG_DATA_FILES
        } else {
            &[]
        };
        self.files.iter().chain(espeak)
    }

    /// Total size of the files the app uses, once installed.
    pub fn installed_size(&self) -> u64 {
        self.all_files().map(|f| f.size).sum()
    }
}

/// The folder of espeak-ng's data inside a voice's model folder.
pub const ESPEAK_NG_DATA_DIR: &str = "espeak-ng-data";

/// The files of `espeak-ng-data` that phonemizing the catalog's languages reads (Spanish, English, French, Italian,
/// Brazilian Portuguese, Dutch and Swedish); the same in every voice archive of `sherpa-onnx` (Kokoro's and Piper's).
/// espeak-ng takes the folder of the first voice loaded, so every voice's folder carries every language.
pub const ESPEAK_NG_DATA_FILES: &[ModelFile] = &[
    ModelFile {
        name: "espeak-ng-data/phontab",
        size: 55_796,
        sha256: "886f3fa402cb0ba73d483aa8ad000af47a6b7cc06293c75a97913fba68a530f6",
    },
    ModelFile {
        name: "espeak-ng-data/phonindex",
        size: 39_074,
        sha256: "3ca7b8fa3b42624e4b0f152707e7a39245fce569aa99ea47c055d9e622fcf0c4",
    },
    ModelFile {
        name: "espeak-ng-data/phondata",
        size: 550_424,
        sha256: "4e0288957874029a8c3c9f41a8f517ad4bf18127046decbdd4b9d1d6807ce3a3",
    },
    ModelFile {
        name: "espeak-ng-data/intonations",
        size: 2_040,
        sha256: "3f8af65fd3eda9759a10f021d61361c120871f463515229c925995c7f90918cc",
    },
    ModelFile {
        name: "espeak-ng-data/es_dict",
        size: 49_252,
        sha256: "3fa93e251eab80838a2d6207ee58c9c847270a65fe3fae98850e0185b5a2186c",
    },
    ModelFile {
        name: "espeak-ng-data/en_dict",
        size: 166_944,
        sha256: "71bd330ba8a2e3e8076e631508208ef49449d6147c17b7bd2b4b1e1468292e35",
    },
    ModelFile {
        name: "espeak-ng-data/lang/roa/es",
        size: 63,
        sha256: "966aa015ea5646d79f0ca4807cf5da7339aabd3782b55cfa5eb0d8c3fc8fc588",
    },
    ModelFile {
        name: "espeak-ng-data/lang/gmw/en-US",
        size: 257,
        sha256: "41534c2a22df5dd4f1052ff9e1a33a3ea7bff5a26b5c02bdad5ba8ddb7524704",
    },
    ModelFile {
        name: "espeak-ng-data/fr_dict",
        size: 63_727,
        sha256: "e399ab924c4d10beef1fc310b30ea56e4ddfd8b4b64b8ed978e9c65394d49b2d",
    },
    ModelFile {
        name: "espeak-ng-data/it_dict",
        size: 152_889,
        sha256: "111f968359c9ebe36b107a2565ba9f258bab337d3cbe37e44871980a8f21ce6b",
    },
    ModelFile {
        name: "espeak-ng-data/pt_dict",
        size: 67_817,
        sha256: "7e8398f15fa4a21db39a213381f28ec0d302b22663c644e865abb61a09c1b004",
    },
    ModelFile {
        name: "espeak-ng-data/nl_dict",
        size: 65_979,
        sha256: "d28641049f98c76b460c3dddde3e2edecb7782c4eb9a3f242391301ff526c83f",
    },
    ModelFile {
        name: "espeak-ng-data/sv_dict",
        size: 47_836,
        sha256: "565f058b14f1c89c6bfa44fc3700793886a39c7818f1037ad1f4961fa7517509",
    },
    ModelFile {
        name: "espeak-ng-data/lang/roa/fr",
        size: 79,
        sha256: "95f44834b48c075dad13eace54d2c98ff79b81aa0074dd67eebaf66c2909eef8",
    },
    ModelFile {
        name: "espeak-ng-data/lang/roa/it",
        size: 109,
        sha256: "0d9069eb9a96db1c55c131b2bb7d1f5255c68fbddc2199ffd3295b52519a3256",
    },
    ModelFile {
        name: "espeak-ng-data/lang/roa/pt-BR",
        size: 109,
        sha256: "84dd4e34c970fadbe32211eadecfdfaab52432479c0911e43300da88a33398ba",
    },
    ModelFile {
        name: "espeak-ng-data/lang/gmw/en",
        size: 140,
        sha256: "4605d5330801de3641c6e366d15f129ea1f5ffbce8722642aba01ace07ab9c83",
    },
    ModelFile {
        name: "espeak-ng-data/lang/gmw/nl",
        size: 23,
        sha256: "56ae04fae28ae9371ed6db28193189e4ee962ba8236f0bcdeef6a06ea4dee374",
    },
    ModelFile {
        name: "espeak-ng-data/lang/gmq/sv",
        size: 25,
        sha256: "02727d3b25fc82409bd2cd1ebb444fdb2d5d3f3de7f76b95fc9ed9164c3e59c3",
    },
];

/// NVIDIA Parakeet TDT 0.6B v3, int8, the only recognizer. Same pins as Android's
/// `ModelArchive.PARAKEET_V3_INT8`. The archive is ours: the files of sherpa-onnx's export
/// at Hugging Face revision `47ae16ff` (the encoder of sherpa-onnx's pull request 4510, which keeps 29 convolutions in
/// float32 and makes fewer errors), unchanged.
/// A folder of the previous version (encoder `1afbe69c…`, 652 282 294 bytes) is not installed: the download replaces
/// it.
pub const PARAKEET_V3_INT8: ModelArchive = ModelArchive {
    id: "parakeet-tdt-0.6b-v3-int8",
    url: "https://get.koecode.ai/models/b9f99ccd44dc60e0b9b07ba4e374a36ef414b8cc78aa68aeb060529d4e6b3e10/sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8.tar.bz2",
    sha256: "b9f99ccd44dc60e0b9b07ba4e374a36ef414b8cc78aa68aeb060529d4e6b3e10",
    size: 487_643_222,
    dir_name: "sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8",
    files: &[
        ModelFile {
            name: "encoder.int8.onnx",
            size: 653_312_901,
            sha256: "269c3819b33395c9a85b68afa6378d76cb52ccb2f38cb9e657285c23e0a1ebe8",
        },
        ModelFile {
            name: "decoder.int8.onnx",
            size: 11_845_274,
            sha256: "0222a86147299d4dee90edf95b6d13827edb42ad8b7c9cf0b2582f030937c0b5",
        },
        ModelFile {
            name: "joiner.int8.onnx",
            size: 6_355_277,
            sha256: "cbd02f3696e9944970111fb439d9c3fd365a80374565f13f2b9c7007d253fc98",
        },
        ModelFile {
            name: "tokens.txt",
            size: 93_939,
            sha256: "d58544679ea4bc6ac563d1f545eb7d474bd6cfa467f0a6e2c1dc1c7d37e3c35d",
        },
    ],
    packing: Packing::TarBz2,
    espeak_ng_data: false,
    license: License {
        spdx: "CC-BY-4.0",
        attribution: "NVIDIA Parakeet TDT 0.6B v3 (nvidia/parakeet-tdt-0.6b-v3), by NVIDIA, licensed under CC BY 4.0; converted to ONNX and quantized to int8 by the sherpa-onnx project.",
        source: "https://huggingface.co/nvidia/parakeet-tdt-0.6b-v3",
    },
};

/// 3D-Speaker's CAM++ speaker verification (VoxCeleb, 512-d), one file of 30 MB, downloaded when the user records
/// their voice for the speaker filter. The voice study's choice: 0.4 % EER on 3 s of
/// clean speech, 29 ms per 3 s segment.
pub const CAMPPLUS_SV_EN_VOXCELEB: ModelArchive = ModelArchive {
    id: "campplus-sv-en-voxceleb-16k",
    url: "https://get.koecode.ai/models/98daf9bcf1c8abf3db374fec4c27a5eda7c58705bb3f180d057b085a72a88bb5/3dspeaker_speech_campplus_sv_en_voxceleb_16k.onnx",
    sha256: "98daf9bcf1c8abf3db374fec4c27a5eda7c58705bb3f180d057b085a72a88bb5",
    size: 29_596_979,
    dir_name: "3dspeaker_speech_campplus_sv_en_voxceleb_16k",
    files: &[ModelFile {
        name: "3dspeaker_speech_campplus_sv_en_voxceleb_16k.onnx",
        size: 29_596_979,
        sha256: "98daf9bcf1c8abf3db374fec4c27a5eda7c58705bb3f180d057b085a72a88bb5",
    }],
    packing: Packing::File,
    espeak_ng_data: false,
    license: License {
        spdx: "Apache-2.0",
        attribution: "CAM++ speaker verification (3D-Speaker, speech_campplus_sv_en_voxceleb_16k), by Alibaba's Speech Lab, licensed under the Apache License 2.0; exported to ONNX by the sherpa-onnx project.",
        source: "https://www.modelscope.cn/models/iic/speech_campplus_sv_en_voxceleb_16k",
    },
};

/// The size of CAM++'s embeddings, and so of the user's voice print.
pub const CAMPPLUS_DIM: usize = 512;

/// Silero VAD, one file of about 630 KB that MAY go inside the app: the same file as Android's assets.
pub const SILERO_VAD: ModelFile = ModelFile {
    name: "silero_vad.onnx",
    size: 643_854,
    sha256: "9e2449e1087496d8d4caba907f23e0bd3f78d91fa552479bb9c23ac09cbb1fd6",
};

/// Where Silero comes from, and its license.
pub const SILERO_VAD_URL: &str =
    "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/silero_vad.onnx";
pub const SILERO_VAD_LICENSE: License = License {
    spdx: "MIT",
    attribution:
        "Silero VAD, Copyright (c) 2020-present Silero Team, licensed under the MIT License.",
    source: "https://github.com/snakers4/silero-vad/blob/master/LICENSE",
};

/// Kokoro-82M v1.0, multilingual: one model with the voices of several languages. The float model, not
/// the int8 one: int8 runs near real time on ARM (RTF 0.8–1.1 on an M2 Max), too slow to speak sentence by sentence.
pub const KOKORO_MULTI_LANG_V1_0: ModelArchive = ModelArchive {
    id: "kokoro-multi-lang-v1_0",
    url: "https://get.koecode.ai/models/60703707bc05ccd48d60e1eb723f38b07d6e474795a0b6a588d7220400e0f7a4/kokoro-multi-lang-v1_0.tar.bz2",
    sha256: "60703707bc05ccd48d60e1eb723f38b07d6e474795a0b6a588d7220400e0f7a4",
    size: 349_886_476,
    dir_name: "kokoro-multi-lang-v1_0",
    files: &[
        ModelFile {
            name: "model.onnx",
            size: 325_560_556,
            sha256: "b40f62b166ac8164b0627ef48a0b358eda0985e272fb03ef5252e7206305da11",
        },
        ModelFile {
            name: "voices.bin",
            size: 28_200_960,
            sha256: "1c5a5b983d3d50d8586d437a51f3faa2da7919ce76a013c081e65671a3447c29",
        },
        ModelFile {
            name: "tokens.txt",
            size: 687,
            sha256: "6ebb6bb288f20f3ae8d004d3c2ca27697da27c037d75e81a60e2a6a663f95425",
        },
        ModelFile {
            name: "LICENSE",
            size: 11_358,
            sha256: "cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30",
        },
    ],
    packing: Packing::TarBz2,
    espeak_ng_data: true,
    license: License {
        spdx: "Apache-2.0",
        attribution: "Kokoro-82M (hexgrad/Kokoro-82M), by hexgrad, model weights and voices licensed under the Apache License 2.0; converted to ONNX by the sherpa-onnx project.",
        source: "https://huggingface.co/hexgrad/Kokoro-82M",
    },
};

/// Piper `en_US-ljspeech-medium`: trained from scratch on LJ Speech (public domain).
pub const PIPER_EN_US_LJSPEECH_MEDIUM: ModelArchive = ModelArchive {
    id: "piper-en_US-ljspeech-medium",
    url: "https://get.koecode.ai/models/3dfb4b759d8be032a4903a9538d128b0fda2a06ab1de6cbc2d93a97e2dd83dba/vits-piper-en_US-ljspeech-medium.tar.bz2",
    sha256: "3dfb4b759d8be032a4903a9538d128b0fda2a06ab1de6cbc2d93a97e2dd83dba",
    size: 67_169_893,
    dir_name: "vits-piper-en_US-ljspeech-medium",
    files: &[
        ModelFile {
            name: "en_US-ljspeech-medium.onnx",
            size: 63_531_507,
            sha256: "8ceba58a4b540d4e7e7e24ad079cf0d92762a4fd334e059f12940787c6c37b3d",
        },
        ModelFile {
            name: "tokens.txt",
            size: 940,
            sha256: "ef3a7e4a8d1af0c9d4dc45aaae1a6242ebe24a7ed6f3d025a49eb29682784c6d",
        },
        ModelFile {
            name: "MODEL_CARD",
            size: 517,
            sha256: "fbee1529c89d36b3fe76d7e9f3f832dce17f44900a52d76a9bda735654766b4d",
        },
    ],
    packing: Packing::TarBz2,
    espeak_ng_data: true,
    license: License {
        spdx: "LicenseRef-PublicDomain",
        attribution: "Piper voice en_US-ljspeech-medium, trained by Bryce Beattie from scratch on the LJ Speech Dataset (Keith Ito and Linda Johnson, public domain); converted for sherpa-onnx by the sherpa-onnx project.",
        source: "MODEL_CARD of vits-piper-en_US-ljspeech-medium (https://huggingface.co/rhasspy/piper-voices/blob/main/en/en_US/ljspeech/medium/MODEL_CARD)",
    },
};

/// Piper `es_ES-carlfm-x_low`: trained from scratch on carlfm's dataset (public domain), 16 kHz.
pub const PIPER_ES_ES_CARLFM_X_LOW: ModelArchive = ModelArchive {
    id: "piper-es_ES-carlfm-x_low",
    url: "https://get.koecode.ai/models/15585c5add2ab1915ce69e8c966c7c9fb0b6afb21f9b92f18110fda5a4787f99/vits-piper-es_ES-carlfm-x_low.tar.bz2",
    sha256: "15585c5add2ab1915ce69e8c966c7c9fb0b6afb21f9b92f18110fda5a4787f99",
    size: 26_520_563,
    dir_name: "vits-piper-es_ES-carlfm-x_low",
    files: &[
        ModelFile {
            name: "es_ES-carlfm-x_low.onnx",
            size: 20_578_720,
            sha256: "f6f79d7d8e6c03ee976dd9a2b4519fe366cffb1cffbd87e75929142179ee5937",
        },
        ModelFile {
            name: "tokens.txt",
            size: 763,
            sha256: "42d1a69ed2b91a51928a711aa228ed9f3dc021c6d359a3e9c4f37eb1d20f80bd",
        },
        ModelFile {
            name: "MODEL_CARD",
            size: 250,
            sha256: "a6e62a3d36c37c7702d877f784001208b952e2bf4d17c72a6b5da442fbefb4b3",
        },
    ],
    packing: Packing::TarBz2,
    espeak_ng_data: true,
    license: License {
        spdx: "LicenseRef-PublicDomain",
        attribution: "Piper voice es_ES-carlfm-x_low, trained from scratch on carlfm01's my-speech-datasets (public domain); converted for sherpa-onnx by the sherpa-onnx project.",
        source: "MODEL_CARD of vits-piper-es_ES-carlfm-x_low (https://huggingface.co/rhasspy/piper-voices/blob/main/es/es_ES/carlfm/x_low/MODEL_CARD)",
    },
};

/// Piper `en_GB-cori-medium`: trained from scratch by Bryce Beattie on LibriVox recordings (public domain).
pub const PIPER_EN_GB_CORI_MEDIUM: ModelArchive = ModelArchive {
    id: "piper-en_GB-cori-medium",
    url: "https://get.koecode.ai/models/49c9a5361bbdd95d7ca9687c4de11e5908481f65e7c7c368960df79949fdac2b/vits-piper-en_GB-cori-medium.tar.bz2",
    sha256: "49c9a5361bbdd95d7ca9687c4de11e5908481f65e7c7c368960df79949fdac2b",
    size: 67_257_412,
    dir_name: "vits-piper-en_GB-cori-medium",
    files: &[
        ModelFile {
            name: "en_GB-cori-medium.onnx",
            size: 63_531_507,
            sha256: "8b0d3cdd77f2878e0aa2048103eabb4d01b334783f99629f042bcf703aeba487",
        },
        ModelFile {
            name: "tokens.txt",
            size: 940,
            sha256: "ef3a7e4a8d1af0c9d4dc45aaae1a6242ebe24a7ed6f3d025a49eb29682784c6d",
        },
        ModelFile {
            name: "MODEL_CARD",
            size: 474,
            sha256: "38d76dfde845837b184668f8bab1c6426ad740b1af0fcebc349037822739e536",
        },
    ],
    packing: Packing::TarBz2,
    espeak_ng_data: true,
    license: License {
        spdx: "LicenseRef-PublicDomain",
        attribution: "Piper voice en_GB-cori-medium, trained from scratch by Bryce Beattie on LibriVox recordings (public domain); converted for sherpa-onnx by the sherpa-onnx project.",
        source: "MODEL_CARD of vits-piper-en_GB-cori-medium (https://huggingface.co/rhasspy/piper-voices/blob/main/en/en_GB/cori/medium/MODEL_CARD)",
    },
};

/// Piper `nl_BE-rdh-medium`: trained from scratch on r-dh's dutch-vl-tts (CC0).
pub const PIPER_NL_BE_RDH_MEDIUM: ModelArchive = ModelArchive {
    id: "piper-nl_BE-rdh-medium",
    url: "https://get.koecode.ai/models/3e99e86fcd1ec1bf04bb68fc9e1588e5b88c4a5fa2ee507bd46ca9a947420d84/vits-piper-nl_BE-rdh-medium.tar.bz2",
    sha256: "3e99e86fcd1ec1bf04bb68fc9e1588e5b88c4a5fa2ee507bd46ca9a947420d84",
    size: 67_047_636,
    dir_name: "vits-piper-nl_BE-rdh-medium",
    files: &[
        ModelFile {
            name: "nl_BE-rdh-medium.onnx",
            size: 63_104_652,
            sha256: "45260062e54e44270d6e3b57c082b3d0d7085e4b542fa2909cf212ffad4b73a0",
        },
        ModelFile {
            name: "tokens.txt",
            size: 763,
            sha256: "42d1a69ed2b91a51928a711aa228ed9f3dc021c6d359a3e9c4f37eb1d20f80bd",
        },
        ModelFile {
            name: "MODEL_CARD",
            size: 244,
            sha256: "a0ac804376a1b4be5aeba0f982e43380bccd105b84af3477208f8a2b0fb89cc3",
        },
    ],
    packing: Packing::TarBz2,
    espeak_ng_data: true,
    license: License {
        spdx: "CC0-1.0",
        attribution: "Piper voice nl_BE-rdh-medium, trained from scratch on r-dh's dutch-vl-tts dataset (CC0 1.0); converted for sherpa-onnx by the sherpa-onnx project.",
        source: "MODEL_CARD of vits-piper-nl_BE-rdh-medium (https://huggingface.co/rhasspy/piper-voices/blob/main/nl/nl_BE/rdh/medium/MODEL_CARD)",
    },
};

/// Piper `sv_SE-nst-medium`: trained from scratch by KBLab (National Library of Sweden) on the NST dataset (CC0).
pub const PIPER_SV_SE_NST_MEDIUM: ModelArchive = ModelArchive {
    id: "piper-sv_SE-nst-medium",
    url: "https://get.koecode.ai/models/5aed0f5ab75135fc3ba6a4f3567e171d72df753305b08a01ca42f79411587f67/vits-piper-sv_SE-nst-medium.tar.bz2",
    sha256: "5aed0f5ab75135fc3ba6a4f3567e171d72df753305b08a01ca42f79411587f67",
    size: 67_144_884,
    dir_name: "vits-piper-sv_SE-nst-medium",
    files: &[
        ModelFile {
            name: "sv_SE-nst-medium.onnx",
            size: 63_104_683,
            sha256: "5de1daa67ae8e52af806bdf2ea027fa03a3a5407ec0d0c744d61aae10a7123b3",
        },
        ModelFile {
            name: "tokens.txt",
            size: 763,
            sha256: "42d1a69ed2b91a51928a711aa228ed9f3dc021c6d359a3e9c4f37eb1d20f80bd",
        },
        ModelFile {
            name: "MODEL_CARD",
            size: 306,
            sha256: "c85d3e26e47d93e9d9b8572d3c89537c3f8ff212595cb9a3fbd2e07c19432317",
        },
    ],
    packing: Packing::TarBz2,
    espeak_ng_data: true,
    license: License {
        spdx: "CC0-1.0",
        attribution: "Piper voice sv_SE-nst-medium, trained from scratch by KBLab at the National Library of Sweden on the NST Swedish speech synthesis dataset (CC0); converted for sherpa-onnx by the sherpa-onnx project.",
        source: "MODEL_CARD of vits-piper-sv_SE-nst-medium (https://huggingface.co/rhasspy/piper-voices/blob/main/sv/sv_SE/nst/medium/MODEL_CARD)",
    },
};

/// Every model the app may download.
pub const ARCHIVES: &[&ModelArchive] = &[
    &PARAKEET_V3_INT8,
    &CAMPPLUS_SV_EN_VOXCELEB,
    &KOKORO_MULTI_LANG_V1_0,
    &PIPER_EN_US_LJSPEECH_MEDIUM,
    &PIPER_ES_ES_CARLFM_X_LOW,
    &PIPER_EN_GB_CORI_MEDIUM,
    &PIPER_NL_BE_RDH_MEDIUM,
    &PIPER_SV_SE_NST_MEDIUM,
];

/// How a voice turns phonemes into sound.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum TtsEngine {
    Kokoro,
    Piper,
}

/// The quality of a voice, as `TtsVoice.ordered` sorts it (higher first).
#[derive(Clone, Copy, Debug, PartialEq, Eq, PartialOrd, Ord)]
pub enum VoiceQuality {
    Low,
    Normal,
    High,
}

/// A voice of the TTS: its id, its language, its quality and the model it depends on.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct TtsVoiceSpec {
    /// Stable id, as the settings store it.
    pub id: &'static str,
    /// BCP-47 language tag.
    pub locale: &'static str,
    pub quality: VoiceQuality,
    pub model: &'static ModelArchive,
    pub engine: TtsEngine,
    /// The speaker inside the model (Kokoro's `voices.bin`; 0 for a one-voice Piper model).
    pub speaker: i32,
    /// The espeak-ng voice that phonemizes its text.
    pub espeak_voice: &'static str,
}

/// The voices of the app: Kokoro's of the languages Parakeet recognizes (its Japanese, Chinese and Hindi voices are
/// not: Parakeet does not recognize them), and the Piper voices that pass the license rule.
pub const TTS_VOICES: &[TtsVoiceSpec] = &[
    TtsVoiceSpec {
        id: "kokoro-ef_dora",
        locale: "es-ES",
        quality: VoiceQuality::High,
        model: &KOKORO_MULTI_LANG_V1_0,
        engine: TtsEngine::Kokoro,
        speaker: 28,
        espeak_voice: "es",
    },
    TtsVoiceSpec {
        id: "kokoro-em_alex",
        locale: "es-ES",
        quality: VoiceQuality::High,
        model: &KOKORO_MULTI_LANG_V1_0,
        engine: TtsEngine::Kokoro,
        speaker: 29,
        espeak_voice: "es",
    },
    TtsVoiceSpec {
        id: "kokoro-af_heart",
        locale: "en-US",
        quality: VoiceQuality::High,
        model: &KOKORO_MULTI_LANG_V1_0,
        engine: TtsEngine::Kokoro,
        speaker: 3,
        espeak_voice: "en-us",
    },
    TtsVoiceSpec {
        id: "piper-en_US-ljspeech-medium",
        locale: "en-US",
        quality: VoiceQuality::Normal,
        model: &PIPER_EN_US_LJSPEECH_MEDIUM,
        engine: TtsEngine::Piper,
        speaker: 0,
        espeak_voice: "en-us",
    },
    TtsVoiceSpec {
        id: "piper-es_ES-carlfm-x_low",
        locale: "es-ES",
        quality: VoiceQuality::Low,
        model: &PIPER_ES_ES_CARLFM_X_LOW,
        engine: TtsEngine::Piper,
        speaker: 0,
        espeak_voice: "es",
    },
    // Kokoro's `voices.bin` holds its 54 voices in alphabetical order: the speaker is the index of the voice's name.
    TtsVoiceSpec {
        id: "kokoro-am_michael",
        locale: "en-US",
        quality: VoiceQuality::High,
        model: &KOKORO_MULTI_LANG_V1_0,
        engine: TtsEngine::Kokoro,
        speaker: 16,
        espeak_voice: "en-us",
    },
    TtsVoiceSpec {
        id: "kokoro-bf_emma",
        locale: "en-GB",
        quality: VoiceQuality::High,
        model: &KOKORO_MULTI_LANG_V1_0,
        engine: TtsEngine::Kokoro,
        speaker: 21,
        espeak_voice: "en",
    },
    TtsVoiceSpec {
        id: "kokoro-bm_george",
        locale: "en-GB",
        quality: VoiceQuality::High,
        model: &KOKORO_MULTI_LANG_V1_0,
        engine: TtsEngine::Kokoro,
        speaker: 26,
        espeak_voice: "en",
    },
    TtsVoiceSpec {
        id: "kokoro-ff_siwis",
        locale: "fr-FR",
        quality: VoiceQuality::High,
        model: &KOKORO_MULTI_LANG_V1_0,
        engine: TtsEngine::Kokoro,
        speaker: 31,
        espeak_voice: "fr",
    },
    TtsVoiceSpec {
        id: "kokoro-if_sara",
        locale: "it-IT",
        quality: VoiceQuality::High,
        model: &KOKORO_MULTI_LANG_V1_0,
        engine: TtsEngine::Kokoro,
        speaker: 36,
        espeak_voice: "it",
    },
    TtsVoiceSpec {
        id: "kokoro-im_nicola",
        locale: "it-IT",
        quality: VoiceQuality::High,
        model: &KOKORO_MULTI_LANG_V1_0,
        engine: TtsEngine::Kokoro,
        speaker: 37,
        espeak_voice: "it",
    },
    TtsVoiceSpec {
        id: "kokoro-pf_dora",
        locale: "pt-BR",
        quality: VoiceQuality::High,
        model: &KOKORO_MULTI_LANG_V1_0,
        engine: TtsEngine::Kokoro,
        speaker: 43,
        espeak_voice: "pt-br",
    },
    TtsVoiceSpec {
        id: "kokoro-pm_alex",
        locale: "pt-BR",
        quality: VoiceQuality::High,
        model: &KOKORO_MULTI_LANG_V1_0,
        engine: TtsEngine::Kokoro,
        speaker: 44,
        espeak_voice: "pt-br",
    },
    TtsVoiceSpec {
        id: "piper-en_GB-cori-medium",
        locale: "en-GB",
        quality: VoiceQuality::Normal,
        model: &PIPER_EN_GB_CORI_MEDIUM,
        engine: TtsEngine::Piper,
        speaker: 0,
        espeak_voice: "en",
    },
    TtsVoiceSpec {
        id: "piper-nl_BE-rdh-medium",
        locale: "nl-BE",
        quality: VoiceQuality::Normal,
        model: &PIPER_NL_BE_RDH_MEDIUM,
        engine: TtsEngine::Piper,
        speaker: 0,
        espeak_voice: "nl",
    },
    TtsVoiceSpec {
        id: "piper-sv_SE-nst-medium",
        locale: "sv-SE",
        quality: VoiceQuality::Normal,
        model: &PIPER_SV_SE_NST_MEDIUM,
        engine: TtsEngine::Piper,
        speaker: 0,
        espeak_voice: "sv",
    },
];

/// The voice with `id`, if there is one.
pub fn voice(id: &str) -> Option<&'static TtsVoiceSpec> {
    TTS_VOICES.iter().find(|v| v.id == id)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn every_pin_is_a_sha256_and_every_id_is_unique() {
        let hex = |s: &str| {
            s.len() == 64
                && s.chars()
                    .all(|c| c.is_ascii_hexdigit() && !c.is_ascii_uppercase())
        };
        for archive in ARCHIVES {
            assert!(hex(archive.sha256), "{}", archive.id);
            let published = match archive.packing {
                Packing::TarBz2 => format!("{}.tar.bz2", archive.dir_name),
                Packing::File => {
                    // The download is the model's only file, with the same pins.
                    assert_eq!(1, archive.files.len(), "{}", archive.id);
                    assert_eq!(
                        (archive.size, archive.sha256),
                        (archive.files[0].size, archive.files[0].sha256)
                    );
                    archive.files[0].name.to_string()
                }
            };
            // One origin, whose path names the bytes: our copy, at its SHA-256.
            assert_eq!(
                format!("{MODELS_BASE_URL}{}/{published}", archive.sha256),
                archive.url,
                "{}",
                archive.id
            );
            assert!(
                archive.all_files().all(|f| hex(f.sha256) && f.size > 0),
                "{}",
                archive.id
            );
            assert_eq!(ARCHIVES.iter().filter(|a| a.id == archive.id).count(), 1);
        }
        assert!(hex(SILERO_VAD.sha256));
        for v in TTS_VOICES {
            assert_eq!(
                TTS_VOICES.iter().filter(|w| w.id == v.id).count(),
                1,
                "{}",
                v.id
            );
            assert!(ARCHIVES.contains(&v.model), "{}", v.id);
            assert!(v.model.espeak_ng_data, "{}", v.id);
        }
    }

    #[test]
    fn there_is_a_spanish_and_an_english_voice() {
        assert!(TTS_VOICES.iter().any(|v| v.locale.starts_with("es")));
        assert!(TTS_VOICES.iter().any(|v| v.locale.starts_with("en")));
    }

    #[test]
    fn no_piece_has_a_non_commercial_license() {
        let licenses = ARCHIVES
            .iter()
            .map(|a| a.license)
            .chain([SILERO_VAD_LICENSE]);
        for l in licenses {
            assert!(!l.spdx.contains("NC"), "{}", l.spdx);
            assert!(!l.attribution.is_empty() && !l.source.is_empty());
        }
    }
}
