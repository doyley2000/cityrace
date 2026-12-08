package app.cityrace.android.feature.race

import android.annotation.SuppressLint
import android.view.MotionEvent
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import app.cityrace.android.BuildConfig
import app.cityrace.android.race.MapFrame
import app.cityrace.android.race.Position
import app.cityrace.android.race.RaceMap
import app.cityrace.android.race.StopPin
import app.cityrace.android.race.TeammatePin
import org.maplibre.android.MapLibre
import org.maplibre.android.camera.CameraUpdateFactory
import org.maplibre.android.geometry.LatLngBounds
import org.maplibre.android.maps.MapLibreMap
import org.maplibre.android.maps.MapView
import org.maplibre.android.maps.Style
import org.maplibre.android.style.expressions.Expression
import org.maplibre.android.style.layers.CircleLayer
import org.maplibre.android.style.layers.FillLayer
import org.maplibre.android.style.layers.Layer
import org.maplibre.android.style.layers.LineLayer
import org.maplibre.android.style.layers.PropertyFactory
import org.maplibre.android.style.layers.SymbolLayer
import org.maplibre.android.style.sources.GeoJsonSource

/**
 * The race on a map (MapLibre): the stops the racer may know about, the racer, and the teammates
 * who share their position. It only draws; what is on it is decided and tested in `race/RaceMap`.
 */
@SuppressLint("ClickableViewAccessibility")
@Composable
fun RaceMapView(pins: List<StopPin>, teammates: List<TeammatePin>, position: Position?, modifier: Modifier = Modifier) {
    val context = LocalContext.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val painter = remember { RacePainter((FRAME_PADDING_DP * context.resources.displayMetrics.density).toInt()) }
    val mapView = remember {
        // MapLibre has to be set up before the first MapView is made.
        MapLibre.getInstance(context)
        MapView(context).apply {
            onCreate(null)
            getMapAsync { map -> painter.attach(map, BuildConfig.MAP_STYLE_URL) }
            // The race screen scrolls. A finger that lands on the map moves the map, not the screen.
            setOnTouchListener { view, event ->
                if (event.actionMasked == MotionEvent.ACTION_DOWN) view.parent?.requestDisallowInterceptTouchEvent(true)
                false
            }
        }
    }
    DisposableEffect(lifecycle, mapView) {
        // A new observer is first told how the screen got to where it is (start, resume), then what follows.
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_START -> mapView.onStart()
                Lifecycle.Event.ON_RESUME -> mapView.onResume()
                Lifecycle.Event.ON_PAUSE -> mapView.onPause()
                Lifecycle.Event.ON_STOP -> mapView.onStop()
                else -> Unit
            }
        }
        lifecycle.addObserver(observer)
        onDispose {
            lifecycle.removeObserver(observer)
            // The map leaves the screen while the app stays in front: wind it down by hand.
            if (lifecycle.currentState.isAtLeast(Lifecycle.State.RESUMED)) mapView.onPause()
            if (lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED)) mapView.onStop()
            mapView.onDestroy()
        }
    }
    val content = remember(pins, teammates, position) { RaceMap.geoJson(pins, teammates, position) }
    val frame = remember(pins, teammates, position) { RaceMap.frame(pins, teammates, position) }
    val inPlay = pins.firstOrNull { it.current }?.id
    AndroidView(
        factory = { mapView },
        modifier = modifier.fillMaxWidth().height(MAP_HEIGHT_DP.dp).clip(RoundedCornerShape(12.dp)),
        update = { painter.show(content, frame, inPlay) }
    )
}

private const val MAP_HEIGHT_DP = 260
private const val FRAME_PADDING_DP = 40

/** Keeps the map between redraws of the screen and puts the race on it. */
private class RacePainter(private val paddingPx: Int) {
    private var map: MapLibreMap? = null
    private var source: GeoJsonSource? = null
    private var content: String = RaceMap.geoJson(emptyList(), emptyList(), null)
    private var frame: MapFrame? = null
    private var inPlay: String? = null
    private var framed = false

    fun attach(map: MapLibreMap, styleUrl: String) {
        this.map = map
        map.uiSettings.setRotateGesturesEnabled(false)
        map.uiSettings.setTiltGesturesEnabled(false)
        map.setStyle(Style.Builder().fromUri(styleUrl)) { style ->
            val source = GeoJsonSource(SOURCE, content)
            style.addSource(source)
            for (layer in layers()) style.addLayer(layer)
            this.source = source
            moveCamera()
        }
    }

    /** Called on every redraw of the screen; does nothing when nothing changed. */
    fun show(content: String, frame: MapFrame?, inPlay: String?) {
        if (content != this.content) {
            this.content = content
            source?.setGeoJson(content)
        }
        // The map frames the whole race once, and again when a new stop comes into play.
        // In between it stays where the racer moved it.
        val reframe = !framed || inPlay != this.inPlay
        this.frame = frame
        this.inPlay = inPlay
        if (reframe) moveCamera()
    }

    private fun moveCamera() {
        val map = map ?: return
        val frame = frame ?: return
        if (source == null) return
        val bounds = LatLngBounds.from(frame.north, frame.east, frame.south, frame.west)
        map.moveCamera(CameraUpdateFactory.newLatLngBounds(bounds, paddingPx))
        framed = true
    }

    private fun layers(): List<Layer> {
        fun kind(value: String) = Expression.eq(Expression.get("kind"), Expression.literal(value))
        val color = Expression.toColor(Expression.get("color"))
        val opacity = Expression.get("opacity")
        return listOf(
            FillLayer("race-area", SOURCE)
                .withFilter(kind(RaceMap.KIND_AREA))
                .withProperties(PropertyFactory.fillColor(color), PropertyFactory.fillOpacity(0.15f)),
            LineLayer("race-area-edge", SOURCE)
                .withFilter(kind(RaceMap.KIND_AREA))
                .withProperties(PropertyFactory.lineColor(color), PropertyFactory.lineWidth(1.5f)),
            CircleLayer("race-stops", SOURCE)
                .withFilter(kind(RaceMap.KIND_STOP))
                .withProperties(
                    PropertyFactory.circleRadius(9f),
                    PropertyFactory.circleColor(color),
                    PropertyFactory.circleStrokeColor(WHITE),
                    PropertyFactory.circleStrokeWidth(2f)
                ),
            SymbolLayer("race-stop-names", SOURCE)
                .withFilter(kind(RaceMap.KIND_STOP))
                .withProperties(
                    PropertyFactory.textField(Expression.get("title")),
                    PropertyFactory.textFont(FONT),
                    PropertyFactory.textSize(13f),
                    PropertyFactory.textAnchor("top"),
                    PropertyFactory.textOffset(arrayOf(0f, 1f)),
                    PropertyFactory.textColor("#1b1b1b"),
                    PropertyFactory.textHaloColor(WHITE),
                    PropertyFactory.textHaloWidth(1.5f)
                ),
            CircleLayer("race-teammates", SOURCE)
                .withFilter(kind(RaceMap.KIND_TEAMMATE))
                .withProperties(
                    PropertyFactory.circleRadius(11f),
                    PropertyFactory.circleColor("#3949ab"),
                    PropertyFactory.circleOpacity(opacity),
                    PropertyFactory.circleStrokeColor(WHITE),
                    PropertyFactory.circleStrokeWidth(2f),
                    PropertyFactory.circleStrokeOpacity(opacity)
                ),
            SymbolLayer("race-teammate-initials", SOURCE)
                .withFilter(kind(RaceMap.KIND_TEAMMATE))
                .withProperties(
                    PropertyFactory.textField(Expression.get("title")),
                    PropertyFactory.textFont(FONT),
                    PropertyFactory.textSize(12f),
                    PropertyFactory.textColor(WHITE),
                    PropertyFactory.textAllowOverlap(true)
                ),
            CircleLayer("race-me", SOURCE)
                .withFilter(kind(RaceMap.KIND_ME))
                .withProperties(
                    PropertyFactory.circleRadius(7f),
                    PropertyFactory.circleColor("#1e88e5"),
                    PropertyFactory.circleStrokeColor(WHITE),
                    PropertyFactory.circleStrokeWidth(3f)
                )
        )
    }

    private companion object {
        const val SOURCE = "race"
        const val WHITE = "#ffffff"

        /** A font the default style serves. Another style needs to serve it too, or the names stay off the map. */
        val FONT = arrayOf("Noto Sans Regular")
    }
}
