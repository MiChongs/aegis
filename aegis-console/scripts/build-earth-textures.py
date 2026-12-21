"""生成地球贴图（public/textures/earth/），登录页、概览首屏与宇宙彩蛋共用。

源图放在同一目录，文件名如下：
  day.jpg     world.topo.bathy.200407.3x21600x10800.jpg（Blue Marble Next Generation 7 月，含海底地形）
              https://assets.science.nasa.gov/content/dam/science/esd/eo/images/bmng/bmng-topography-bathymetry/july/
  base.jpg    world.200407.3x21600x10800.jpg（同一月份，海洋为统一底色，用来抠水体遮罩）
              https://assets.science.nasa.gov/content/dam/science/esd/eo/images/bmng/bmng-base/july/
  night.jpg   BlackMarble_2016_3km.jpg（Black Marble 2016 城市灯光）
              https://assets.science.nasa.gov/content/dam/science/esd/eo/images/imagerecords/144000/144898/
  clouds.png  cloud_combined_8192（Blue Marble 合成云图，8192×4096 灰度）
              https://eoimages.gsfc.nasa.gov/images/imagerecords/57000/57747/
以上影像由 NASA Earth Observatory 提供。海拔取自 AWS Terrain Tiles（terrarium 编码，
https://registry.opendata.aws/terrain-tiles/），脚本自动下载到 <源图目录>/terrain。

产物：
  day / night / clouds 各有 2k（概览、低端设备）、4k（登录页、宇宙彩蛋）与 8k（登录页，性能充足时）三档
  relief-2k / 4k.avif  R、G 为向东、向北的坡度（见 encode_slope），B 为水体遮罩；4:4:4 采样，三个通道互不串色
  water-4k.png    单独的水体遮罩，宇宙彩蛋用

用法：python scripts/build-earth-textures.py <源图目录>（需要 Pillow 11.3 以上与 numpy）
"""

import math
import os
import sys
import urllib.request
from concurrent.futures import ThreadPoolExecutor

import numpy as np
from PIL import Image

Image.MAX_IMAGE_PIXELS = None
OUT = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "public", "textures", "earth")
SIZES = {"2k": (2048, 1024), "4k": (4096, 2048), "8k": (8192, 4096)}
OCEAN_RGB = np.array([2, 5, 20])

TERRAIN_URL = "https://s3.amazonaws.com/elevation-tiles-prod/terrarium/{z}/{x}/{y}.png"
TERRAIN_ZOOM = 5
EARTH_CIRCUMFERENCE_M = 40_075_017
# 着色器按同一个上限解码（hero-globe-shaders.ts 的 SLOPE_LIMIT）
SLOPE_LIMIT = 0.12


def fetch_tile(source: str, x: int, y: int) -> None:
    path = os.path.join(source, "terrain", f"{TERRAIN_ZOOM}-{x}-{y}.png")
    if os.path.exists(path):
        return
    url = TERRAIN_URL.format(z=TERRAIN_ZOOM, x=x, y=y)
    for attempt in range(4):
        try:
            data = urllib.request.urlopen(url, timeout=30).read()
            break
        except OSError:
            if attempt == 3:
                raise
    with open(path + ".part", "wb") as file:
        file.write(data)
    os.replace(path + ".part", path)


def load_elevation(source: str) -> np.ndarray:
    """拼好墨卡托瓦片，再按纬度重采样成等距圆柱投影（4096×2048，单位米，海面以下记 0）。"""
    count = 2**TERRAIN_ZOOM
    os.makedirs(os.path.join(source, "terrain"), exist_ok=True)
    tiles = [(x, y) for y in range(count) for x in range(count)]
    with ThreadPoolExecutor(32) as pool:
        list(pool.map(lambda tile: fetch_tile(source, *tile), tiles))

    mercator = np.empty((count * 256, count * 256), dtype=np.float32)
    for x, y in tiles:
        with Image.open(os.path.join(source, "terrain", f"{TERRAIN_ZOOM}-{x}-{y}.png")) as tile:
            rgb = np.asarray(tile.convert("RGB"), dtype=np.float32)
        height = rgb[..., 0] * 256 + rgb[..., 1] + rgb[..., 2] / 256 - 32768
        mercator[y * 256 : y * 256 + 256, x * 256 : x * 256 + 256] = height
    np.maximum(mercator, 0, out=mercator)

    width, rows = SIZES["4k"]
    # 经度方向先两两平均到 4096 列，再按行插值
    mercator = mercator.reshape(count * 256, width, -1).mean(axis=2)
    latitude = np.radians(90 - (np.arange(rows * 2) + 0.5) * 180 / (rows * 2))
    limit = math.radians(85.05)
    clipped = np.clip(latitude, -limit, limit)
    position = (0.5 - np.arcsinh(np.tan(clipped)) / (2 * math.pi)) * count * 256 - 0.5
    position = np.clip(position, 0, count * 256 - 1.001)
    low = position.astype(int)
    mix = (position - low)[:, None].astype(np.float32)
    sampled = mercator[low] * (1 - mix) + mercator[low + 1] * mix
    return sampled.reshape(rows, 2, width).mean(axis=1)


def encode_slope(slope: np.ndarray) -> np.ndarray:
    """坡度开方后量化：平缓地形分到更多的级数，不出现等高线状的台阶。0 对应 128。"""
    unit = np.clip(slope / SLOPE_LIMIT, -1, 1)
    return np.round(128 + 127 * np.sign(unit) * np.sqrt(np.abs(unit))).astype(np.uint8)


def build_relief(source: str) -> None:
    width, rows = SIZES["4k"]
    with Image.open(os.path.join(source, "base.jpg")) as image:
        world = np.asarray(image, dtype=np.int16)
    mask = (np.abs(world - OCEAN_RGB).sum(axis=2) < 18).astype(np.uint8) * 255
    del world
    water = Image.fromarray(mask).resize((width, rows), Image.BOX)
    water.save(os.path.join(OUT, "water-4k.png"), optimize=True)

    height = load_elevation(source)
    latitude = np.radians(90 - (np.arange(rows) + 0.5) * 180 / rows)[:, None]
    step = EARTH_CIRCUMFERENCE_M / width
    east = (np.roll(height, -1, axis=1) - np.roll(height, 1, axis=1)) / (2 * step * np.maximum(np.cos(latitude), 0.15))
    north = -np.gradient(height, step, axis=0)
    save_relief("4k", east, north, water)
    half = lambda slope: slope.reshape(rows // 2, 2, width // 2, 2).mean(axis=(1, 3))
    save_relief("2k", half(east), half(north), water.resize(SIZES["2k"], Image.BOX))


def save_relief(tier: str, east: np.ndarray, north: np.ndarray, water: Image.Image) -> None:
    relief = np.dstack([encode_slope(east), encode_slope(north), np.asarray(water)])
    Image.fromarray(relief).save(os.path.join(OUT, f"relief-{tier}.avif"), quality=82, subsampling="4:4:4", speed=4)


def build_imagery(source: str, name: str, file: str, quality: dict[str, int]) -> None:
    with Image.open(os.path.join(source, file)) as image:
        image = image.convert("RGB")
    for tier, size in SIZES.items():
        scaled = image if image.size == size else image.resize(size, Image.LANCZOS)
        scaled.save(os.path.join(OUT, f"{name}-{tier}.webp"), "WEBP", quality=quality[tier], method=5)


def main(source: str) -> None:
    os.makedirs(OUT, exist_ok=True)
    with ThreadPoolExecutor(4) as pool:
        jobs = [
            pool.submit(build_relief, source),
            pool.submit(build_imagery, source, "day", "day.jpg", {"2k": 86, "4k": 86, "8k": 82}),
            pool.submit(build_imagery, source, "night", "night.jpg", {"2k": 86, "4k": 86, "8k": 82}),
            pool.submit(build_imagery, source, "clouds", "clouds.png", {"2k": 80, "4k": 80, "8k": 74}),
        ]
        for job in jobs:
            job.result()


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else ".")
