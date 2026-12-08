package dev.orbit.selfhosted.feature.about

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.AdminPanelSettings
import androidx.compose.material.icons.rounded.Dns
import androidx.compose.material.icons.rounded.Emergency
import androidx.compose.material.icons.rounded.HistoryToggleOff
import androidx.compose.material.icons.rounded.LocationOff
import androidx.compose.material.icons.rounded.TripOrigin
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import dev.orbit.selfhosted.BuildConfig
import dev.orbit.selfhosted.R
import dev.orbit.selfhosted.core.design.OrbitGroup
import dev.orbit.selfhosted.core.design.OrbitGroupDivider
import dev.orbit.selfhosted.core.design.OrbitSpacing
import dev.orbit.selfhosted.core.design.OrbitTopAppBar

private data class PrivacyPromise(
    val icon: ImageVector,
    val title: Int,
    val description: Int,
)

private val privacyPromises = listOf(
    PrivacyPromise(Icons.Rounded.LocationOff, R.string.about_promise_sharing_title, R.string.about_promise_sharing_body),
    PrivacyPromise(Icons.Rounded.HistoryToggleOff, R.string.about_promise_history_title, R.string.about_promise_history_body),
    PrivacyPromise(Icons.Rounded.AdminPanelSettings, R.string.about_promise_admin_title, R.string.about_promise_admin_body),
    PrivacyPromise(Icons.Rounded.Dns, R.string.about_promise_server_title, R.string.about_promise_server_body),
    PrivacyPromise(Icons.Rounded.Emergency, R.string.about_promise_sos_title, R.string.about_promise_sos_body),
)

@Composable
fun AboutPage(onBack: () -> Unit) {
    BackHandler(onBack = onBack)
    Column(modifier = Modifier.fillMaxSize()) {
        OrbitTopAppBar(
            title = stringResource(R.string.about_title),
            navigationIcon = Icons.AutoMirrored.Rounded.ArrowBack,
            navigationContentDescription = stringResource(R.string.back),
            onNavigateBack = onBack,
        )
        Column(
            modifier = Modifier
                .fillMaxSize()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = OrbitSpacing.lg)
                .padding(bottom = OrbitSpacing.xl),
            verticalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(vertical = OrbitSpacing.lg),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(OrbitSpacing.xs),
            ) {
                Box(
                    modifier = Modifier
                        .size(OrbitSpacing.xxl * 2)
                        .clip(CircleShape)
                        .background(MaterialTheme.colorScheme.primaryContainer),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        Icons.Rounded.TripOrigin,
                        contentDescription = null,
                        tint = MaterialTheme.colorScheme.onPrimaryContainer,
                        modifier = Modifier.size(OrbitSpacing.xxl),
                    )
                }
                Text(stringResource(R.string.app_name), style = MaterialTheme.typography.headlineSmall)
                Text(
                    stringResource(R.string.about_version, BuildConfig.VERSION_NAME),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            OrbitGroup {
                privacyPromises.forEachIndexed { index, promise ->
                    if (index > 0) OrbitGroupDivider()
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = OrbitSpacing.lg, vertical = OrbitSpacing.md),
                        horizontalArrangement = Arrangement.spacedBy(OrbitSpacing.lg),
                    ) {
                        Icon(
                            imageVector = promise.icon,
                            contentDescription = null,
                            tint = MaterialTheme.colorScheme.primary,
                            modifier = Modifier.padding(top = OrbitSpacing.unit / 2),
                        )
                        Column(verticalArrangement = Arrangement.spacedBy(OrbitSpacing.unit / 2)) {
                            Text(stringResource(promise.title), style = MaterialTheme.typography.titleSmall)
                            Text(
                                stringResource(promise.description),
                                style = MaterialTheme.typography.bodySmall,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }
        }
    }
}
