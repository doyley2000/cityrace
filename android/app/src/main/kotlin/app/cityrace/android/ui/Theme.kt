package app.cityrace.android.ui

import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.material3.lightColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

private val Navy = Color(0xFF14213D)
private val Amber = Color(0xFFFCA311)

private val LightColors = lightColorScheme(primary = Navy, secondary = Amber)
private val DarkColors = darkColorScheme(primary = Amber, secondary = Navy)

@Composable
fun CityRaceTheme(
    darkTheme: Boolean = isSystemInDarkTheme(),
    content: @Composable () -> Unit,
) {
    MaterialTheme(
        colorScheme = if (darkTheme) DarkColors else LightColors,
        content = content,
    )
}
